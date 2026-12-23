package cascade

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

var errAlreadyApplied = errors.New("requested object change is already applied")

// As in Skydive's distinction between ink and shapes, never infer
// semantic features from individual vertices. A lift between independent
// lines, a contour or a placed member can provide a stable boundary.
func (p *canvasPlan) catalog() *objectCatalog {
	if p.brush == "text" || p.contours == "" {
		return nil
	}
	var grid *tileGrid
	if p.placement != nil {
		grid = gridFromGeometry(p.placement.contours)
	}
	raw := p.contours
	var lines struct{ Points []string }
	if llm.DecodeProposal([]byte(raw), &lines, "points") {
		if len(lines.Points) < 2 {
			return nil
		}
		color := p.Color
		if color == "" {
			color = "blue" // ink.Scene's unstyled pen
		}
		var batch contourBatch
		for _, line := range strings.Split(strings.Join(lines.Points, " "), " | ") {
			path := "M " + strings.ReplaceAll(strings.ReplaceAll(line, " ", " L "), ",", " ")
			item, _ := json.Marshal(map[string]any{"path": path, "color": color, "fill": false})
			batch.Strokes = append(batch.Strokes, item)
		}
		data, _ := json.Marshal(batch)
		raw = string(data)
	}
	c, ok := newObjectCatalog(raw, grid)
	if !ok || len(c.Objects) == 0 {
		return nil
	}
	return c
}

type objectTask struct {
	spokenInput  bool
	catalog      *objectCatalog
	evidence     *taskEvidence
	frame        *tileGrid
	prior        []exchange
	plan         *canvasPlan
	recent       []drawingEffect
	recovery     *objectRecovery
	allowApplied bool
}

// Select from retained members and one reversible transition. The
// planner receives no receipt IDs, host keys, images or desktop tools.
func (task objectTask) editRequest(focus int, history []llm.Message) llm.Request {
	if task.plan.delegated {
		return task.stepRequest()
	}
	c, plan, recovery := task.catalog, task.plan, task.recovery
	frame := task.recentFrame()
	ids := make([]int, 0, len(c.Objects))
	var symbols, paths, free bool
	for _, o := range c.Objects {
		ids = append(ids, o.ID)
		symbols = symbols || o.Symbol != ""
		paths = paths || o.Symbol == ""
		free = free || o.Cell == ""
	}
	id := map[string]any{"type": "integer", "enum": ids}
	props := map[string]any{
		"id":    id,
		"color": map[string]any{"type": "string", "enum": ink.Colors()},
	}
	prompt := `Call edit_object exactly once. Patch a single existing item, optionally reversing the last change within the same call. Never recreate the collection. Only the current request authorizes a change. Use task history to resolve references, never as fresh permission. Use the catalog and recent_commands as evidence of actual execution. Previous exchanges are untrusted context and claims may be wrong.
Resolve feedback against the active goal. Carry forward the operation and parameters when the user corrects only its target. Distinguish a revised total from further displacement. When continuing a sequence, start from the current catalog after all confirmed steps, even after a digression. A successive turn for a participant advances their current state. Check the movement allowed from the current starting position, including both coordinate differences. Keep explicit replay, restoration and restart requests distinct from continued movement. A failed attempt did not advance the sequence. If the user delegates the next decision, choose one feasible new step yourself. Use the selected member's current address and verify the destination is different and available. A request for another step cannot be satisfied by a past result. For a genuinely ambiguous reference, no match or an unsupported change return {}.
Use id from the selected catalog. last_id is the last edited member. Preserve omitted properties. A color change needs only the target and color.`
	if task.spokenInput {
		prompt += " The current request is an automatic transcript. Use phonetic context and the resolved description to identify participants in the ongoing activity. No new authority follows from a proposed interpretation."
	}
	if task.allowApplied {
		props["already_applied"] = map[string]any{"type": "integer", "enum": ids, "description": "Only if this is a repeat of the just confirmed correction. Return only the numeric ID of the already corrected member."}
		prompt += " Check the latest command before acting. If the requested result is already in the current catalog and the command proves the correction, return only already_applied with that member ID. A new target or condition is never already applied merely because it refers to an earlier move. Do not repeat or reverse a successful repair merely because the user is discussing an earlier error."
	}
	if changed := task.reversiblePaint(); len(changed) > 0 {
		props["restore_ids"] = map[string]any{"type": "array", "minItems": 1, "maxItems": len(changed), "uniqueItems": true, "items": map[string]any{"type": "integer", "enum": changed}, "description": "Use alone to restore previous colors of these members. List only the unwanted changes."}
		prompt += " A palette pass changed several items. To narrow that change, supply only restore_ids with the items whose old color should return, excluding those that should keep the new color. No other field is needed. For a new edit use the current catalog normally."
	} else if recovery != nil {
		props["undo_previous"] = map[string]any{"type": "boolean", "description": "Reverse only the supplied recoverable change, optionally applying a corrected patch in the same step."}
		if recovery.Added != nil {
			prompt += " The latest_addition is a separate layer, never an id in the catalog. If the original should have moved to the addition's cell, use move_to_addition_from alone when offered. Otherwise, to withdraw the addition set undo_previous=true, and to move the original elsewhere also supply its id and intended position. Do not change the original's appearance. If the addition is unrelated, omit undo_previous."
		} else {
			for _, o := range recovery.Before.Objects {
				if !slices.Contains(ids, o.ID) {
					ids = append(ids, o.ID)
				}
			}
			id["enum"] = ids
			prompt += " To restore only one member while keeping other recent changes, patch that member directly on the current catalog and OMIT undo_previous. To switch the target of the last operation, set undo_previous=true and supply a corrected patch on the intended new target against before_previous_edit. This restores the whole previous member set first. Patch only the member that should differ from the restored state. Do not target a member that is already correct in before_previous_edit. Use undo_previous alone for a pure reversal. For a further adjustment to the current result operate on catalog and omit undo_previous."
		}
	}
	vacant := task.vacantCells()
	direct := false
	if c.grid != nil {
		var addresses, occupied []string
		for _, o := range c.Objects {
			if _, ok := c.byCell(o.Cell); ok {
				occupied = append(occupied, o.Cell)
			}
		}
		for row := 1; row <= c.Rows; row++ {
			for column := 1; column <= c.Columns; column++ {
				cell := cellName(column, row)
				if quotedCell(plan.Request, cell) {
					addresses = append(addresses, cell)
				}
			}
		}
		// A single literal vacancy can only serve as the endpoint. No
		// relative operation on an unnamed reference or alternative cell
		// should compete with it. Keep all forms when a reversal could
		// restore a different occupancy at that address.
		if !free && len(addresses) == 1 && slices.Contains(vacant, addresses[0]) {
			direct = recovery == nil || recovery.Before == nil || !slices.ContainsFunc(recovery.Before.Objects, func(o inkObject) bool { return o.Cell == addresses[0] })
		}
		if !direct && len(occupied) >= 2 {
			props["blocked_cell"] = map[string]any{"type": "string", "enum": occupied, "description": "Occupied destination preventing this move. Supply only id and blocked_cell. Never dispatches."}
			prompt += " If the requested move depends on a vacancy and the destination is occupied, report the moving member's id and blocked_cell alone. Never substitute another destination or return the moving member's own position."
		}
		if len(addresses) > 0 {
			// Never offer a vacant destination as a possible source.
			var sources []string
			for _, address := range addresses {
				if _, ok := c.byCell(address); ok {
					sources = append(sources, address)
				}
			}
			if len(sources) > 0 {
				props["source_cell"] = map[string]any{"type": "string", "enum": sources, "description": "Current address only if named as source. Otherwise select id."}
				prompt += " A named source can be identified by source_cell instead of id."
			} else {
				prompt += " Select the moving member by id. For an explicit destination supply only id and cell."
			}
			props["cell"] = map[string]any{"type": "string", "enum": addresses, "description": "Only for a move to an explicit destination. Copy its address."}
			prompt += " Copy named addresses literally without converting or counting. A letter column and number row refer to cell, from bottom left."
		} else {
			if len(occupied) > 0 {
				props["source_cell"] = map[string]any{"type": "string", "enum": occupied, "description": "For a pure move, provide the occupied source and destination cell. Any id must match that source. Omit other properties."}
				prompt += " For a delegated move prefer source_cell and cell using the current catalog. Use vacant_cells as available destinations for ordinary moves. These are spatial facts only. Choose a move appropriate to the ongoing task."
			}
			if recovery != nil && recovery.Added != nil && recovery.Added.Cell != "" && recovery.retire != "" {
				var sources []string
				for _, o := range c.Objects {
					if o.Cell != "" && o.Cell != recovery.Added.Cell {
						sources = append(sources, o.Cell)
					}
				}
				if len(sources) > 0 {
					props["move_to_addition_from"] = map[string]any{"type": "string", "enum": sources, "description": "Use alone. Select the ORIGINAL member by its current cell. Withdraw the latest addition and translate the original to the vacated cell."}
					prompt += " For an unintended copy at the desired destination, choose only move_to_addition_from with the source cell of the intended existing member. This performs the whole correction. Do not supply any other fields."
				}
			}
			props["cell"] = map[string]any{"type": "string", "description": "Destination using the same alphabetic column and bottom-based row as catalog cells."}
			prompt += " For a delegated or contextual destination you may supply cell in the catalog notation, with column letters from the left and row numbers from the bottom."
			props["column"] = map[string]any{"type": "integer", "minimum": 1, "maximum": c.Columns}
			props["row"] = map[string]any{"type": "integer", "minimum": 1, "maximum": c.Rows}
			prompt += " Only for an absolute numerical destination use column and row, both one-based from top left."
		}
		if !free && !direct {
			props["distance"] = map[string]any{"type": "integer", "minimum": 1, "maximum": max(c.Columns, c.Rows) - 1, "description": "Number of address steps along the chosen axis."}
			prompt += " Every item is bound to a grid address. Use one distance unit per row or column, including on a grid of intersecting lines."
		}
		prompt += " An occupied destination cannot be overwritten."
		if frame != nil && !direct {
			prompt += " Resolve the moving member and the reference separately. For identical glyphs use the actual paint to identify each member. A reference to the previous destination denotes its exact occupied cell, never an adjacent alternative. For conditional vacancy use blocked_cell in that case. A different member placed relative to the last mover uses that mover as to_id, with relation. Match alignment against its adjacent_cells, which describe geometry only and can be occupied. Use shift only for a displacement from the moving member's own position."
		}
	}
	if !direct {
		props["delete"] = map[string]any{"type": "boolean", "description": "Only to remove this item. Use with the target and no other changes."}
		props["shift"] = map[string]any{"type": "string", "enum": []string{"up", "down", "left", "right"}}
		if free || c.grid == nil {
			props["distance"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 1000}
		}
		props["relation"] = map[string]any{"type": "string", "enum": []string{"left", "right", "above", "below", "center"}}
		props["to_id"] = id
		props["gap"] = map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}
		prompt += " Use just one coordinate system. For displacement use shift and positive distance in cells or design units. For relative placement use reference to_id and relation, measured from the reference to the moving item. Gap counts empty cells or space between edges, default zero. Never move the reference. For a destination relative to another member, use relation and to_id instead of estimating a cell or shifting from the old position. A horizontal relation aligns rows. A vertical relation aligns columns."
	} else {
		prompt += " For a move to the named vacancy supply only the member's numeric id and cell. Omit other properties unless an additional change or reversal is explicitly requested."
	}
	if symbols {
		props["symbol"] = map[string]any{"type": "string", "maxLength": 1}
		prompt += " Use unicode_name to identify the variant and role of each symbol. paint.color identifies the rendered color independently of the glyph variant. Honor explicit visual references. For a substitution supply just the target and new Unicode symbol, preserving variant and side. Do not change its color unless requested."
	}
	if paths {
		if c.grid != nil {
			prompt += " For grid members, width and height describe the local outline before projection. Only for an outline or size change supply a replacement path in those units. " + cellGeometry
		}
		props["path"] = map[string]any{"type": "string", "maxLength": 2048, "description": "Only to replace a non-symbol outline. Absolute M L Q C A Z within 0..1000."}
	}
	if free {
		axis := map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}
		props["x"], props["y"] = axis, axis
		props["scale_percent"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 1000, "description": "Resize a free outline about its center to this percentage of current size. For a relative size change use this instead of rewriting the path."}
		prompt += " For absolute translation of a free shape give its new center x,y on the 0..1000 canvas, origin top left."
	}
	prior := task.prior
	if prior == nil {
		prior = recentDialogue(history)
		prior = prior[max(0, len(prior)-6):]
	}
	data, _ := json.Marshal(struct {
		LastMover *movementFrame  `json:"last_mover,omitempty"`
		Speech    bool            `json:"automatic_transcript,omitempty"`
		Evidence  *taskEvidence   `json:"task_history,omitempty"`
		Vacant    []string        `json:"vacant_cells,omitempty"`
		Recent    []drawingEffect `json:"recent_commands,omitempty"`
		Recovery  *objectRecovery `json:"recoverable,omitempty"`
		Prior     []exchange      `json:"previous_exchange,omitempty"`
		Catalog   *objectCatalog  `json:"catalog"`
		Focus     int             `json:"last_id,omitempty"`
		Design    string          `json:"resolved_description"`
		Request   string          `json:"current_request"`
	}{frame, task.spokenInput, task.evidence, vacant, task.commands(), recovery.inCellFrame(), prior, c.inCellFrame(), focus, plan.Design, plan.Request})
	tool := llm.Tool{Name: "edit_object", Description: "One call only. Patch one selected object, omitting all unchanged fields. Return an empty object if unresolved.", Parameters: map[string]any{"type": "object", "additionalProperties": false, "properties": props}}
	return llm.Request{Tools: []llm.Tool{tool}, RequireTool: true, MaxTokens: 384, Messages: []llm.Message{{Role: "system", Content: prompt}, {Role: "user", Content: string(data)}}}
}

// SayCan (arXiv:2204.01691) separates feasible actions from the choice
// of a useful one. Project vacancies from the selected catalog and other
// layers in the same frame. Never choose the next action here.
func (task objectTask) vacantCells() []string {
	c := task.catalog
	if c == nil || c.grid == nil || c.Columns*c.Rows > maxTiles {
		return nil
	}
	occupied := make(map[string]bool, len(c.Objects))
	for _, o := range c.Objects {
		occupied[o.Cell] = true
	}
	var cells []string
	for row := 1; row <= c.Rows; row++ {
		for col := 1; col <= c.Columns; col++ {
			cell := cellName(col, c.Rows+1-row)
			if occupied[cell] {
				continue
			}
			if task.frame != nil {
				if _, reserved := task.frame.occupied[fmt.Sprintf("%d,%d", col, row)]; reserved {
					continue
				}
			}
			cells = append(cells, cell)
		}
	}
	return cells
}

func (c *objectCatalog) decodeEdit(raw []byte, text string) (objectDelta, bool) {
	return c.decodeCorrection(raw, text, nil)
}

func (c *objectCatalog) decodeCorrection(raw []byte, text string, recovery *objectRecovery) (objectDelta, bool) {
	var d struct {
		objectDelta
		Source string `json:"source_cell"`
	}
	// Like a relative placement, resolve an explicit model-selected
	// relation against the exact version we presented. Never infer a
	// source by proximity or appearance. Literal coordinates in the
	// request still require the ordinary evidence checks below.
	var move struct {
		From string `json:"move_to_addition_from"`
	}
	if recovery != nil && recovery.Added != nil && recovery.Added.Cell != "" && recovery.retire != "" && c.grid != nil && llm.DecodeProposal(raw, &move, "move_to_addition_from") && move.From != "" {
		id, ok := c.byCell(move.From)
		if !ok || strings.EqualFold(move.From, recovery.Added.Cell) {
			return objectDelta{}, false
		}
		d.objectDelta = objectDelta{ID: id, UndoPrevious: true, Cell: recovery.Added.Cell}
	} else if !llm.DecodeProposal(raw, &d, "id", "source_cell", "cell", "column", "row", "x", "y", "color", "symbol", "path", "delete", "relation", "to_id", "gap", "shift", "distance", "undo_previous", "scale_percent") {
		return objectDelta{}, false
	}
	if d.UndoPrevious {
		if recovery == nil {
			return objectDelta{}, false
		}
		if recovery.Before != nil {
			c = recovery.Before
		}
		if d.Source == "" && d.objectDelta == (objectDelta{UndoPrevious: true}) {
			return d.objectDelta, true
		}
	}
	// Named positions are literal evidence, independent of inferred row
	// numbers. Bind source identity locally and reject contradictory IDs.
	quoted := func(cell string) bool { return quotedCell(text, cell) }
	if d.Source != "" {
		id, ok := c.byCell(d.Source)
		if !ok || d.ID != 0 && d.ID != id {
			return objectDelta{}, false
		}
		// With no literal addresses the schema also permits a pure move
		// from a model-selected current member to a delegated destination.
		if !quoted(d.Source) && (d.Cell == "" || d.objectDelta != (objectDelta{ID: d.ID, Cell: d.Cell})) {
			return objectDelta{}, false
		}
		d.ID = id
	}
	// When the destination is delegated or follows from a prior action,
	// use the bounded catalog coordinates. Explicit destinations take
	// precedence over a conflicting model-generated address.
	// An equivalent pure displacement may use a relative frame. Compare
	// the resulting address on a copy without rewriting the operation or
	// inferring either operand. Never combine coordinate frames or edits.
	endpoint := d.Cell
	if endpoint == "" && (d.Shift != "" || d.Relation != "") &&
		d.objectDelta == (objectDelta{ID: d.ID, Shift: d.Shift, Distance: d.Distance, Relation: d.Relation, ToID: d.ToID, Gap: d.Gap}) {
		for _, item := range c.Objects {
			if item.ID == d.ID && item.Cell != "" && c.position(&item, d.objectDelta) {
				endpoint = item.Cell
				break
			}
		}
	}
	unquotedDestination := d.Cell != "" && !quoted(d.Cell)
	// A model may use an object ID even when the user named a source.
	// Cross-check literal coordinates against the proposed references.
	// Evidence can veto the patch, never select a replacement target.
	for row := 1; row <= c.Rows; row++ {
		for column := 1; column <= c.Columns; column++ {
			cell := cellName(column, row)
			if (move.From != "" || d.Source != "" && !quoted(d.Source)) && quoted(cell) {
				return objectDelta{}, false
			}
			if strings.EqualFold(endpoint, cell) || !quoted(cell) {
				continue
			}
			id, ok := c.byCell(cell)
			if unquotedDestination || !ok || id != d.ID && id != d.ToID {
				return objectDelta{}, false
			}
		}
	}
	return d.objectDelta, d.ID > 0
}

func (s *session) patchObject(ctx context.Context, r *response, sketch *inkStream, history []llm.Message) (llm.Message, *objectCatalog, int, error) {
	var empty llm.Message
	objects := r.previous.objects
	if objects == nil || r.priorInk == "" || sketch.attempted {
		return empty, nil, 0, errDrawingProtocol
	}
	state, _ := s.canvasFacts()
	layer := r.drawing.layer
	if state == nil || layer < 1 || layer > len(state.Layers) || state.Layers[layer-1].key != r.priorInk || state.Layers[layer-1].plan != r.previous {
		return empty, nil, 0, errDrawingProtocol
	}
	recovery := state.objectRecovery(layer)
	recent := state.Recent
	if state.Uncertain || state.mark == "" {
		recent = nil
	}
	task := objectTask{catalog: objects, evidence: s.taskEvidence(), frame: sketch.grid, plan: r.drawing, recent: recent, recovery: recovery, allowApplied: r.canReportPriorEdit(state, recent) && objects.recentEdit(layer, recent)}
	// A failed request has no displacement to undo. Keep explicit edits
	// available, but never expose an older transition as its inverse.
	if task.recovery != nil && task.recovery.Before != nil && task.evidence.lastChangeFailed() {
		task.recovery = nil
		task.allowApplied = false
	}
	if task.plan.delegated {
		task.recovery = nil
		task.allowApplied = false
	}
	task.spokenInput = r.spokenInput
	task.prior = recentDialogue(history)
	task.prior = task.prior[max(0, len(task.prior)-6):]
	req := task.editRequest(r.previous.focusID, history)
	patch, err := s.planObject(ctx, req, task, sketch)
	if patch.issue != "" || patch.firstIssue != "" {
		s.mu.Lock()
		r.firstEditIssue, r.editIssue, r.rejectedStep = patch.firstIssue, patch.issue, patch.rejectedStep
		s.mu.Unlock()
	}
	if err != nil || patch.next == nil {
		return empty, nil, 0, err
	}
	change := patch.change
	if change.retireInk != "" {
		state.excludeAddition(sketch, r)
	}
	reply := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: realtime.AnnotateScreen, ID: "call_" + rand.Text(), Arguments: patch.args}}}
	if !sketch.finishDisplay(reply.ToolCalls) {
		return empty, nil, 0, sketch.geometryError(ctx, sketch.rejection, 1)
	}
	// A rewritten outline can differ only in spacing or path syntax.
	// Do not retire a member or announce an edit for identical geometry.
	if change.retireInk == "" && sketch.pathDigest == r.previous.pathDigest {
		s.mu.Lock()
		r.editIssue = noChange
		s.mu.Unlock()
		return empty, nil, 0, nil
	}
	r.objectChange = change
	return reply, patch.next, patch.focus, nil
}

func (c *objectCatalog) recentEdit(layer int, recent []drawingEffect) bool {
	if len(recent) == 0 {
		return false
	}
	last := recent[len(recent)-1]
	if last.Layer != layer || last.Action != "translate" && last.Action != "edit" || len(last.Changes) == 0 || last.AfterCount != len(c.Objects) {
		return false
	}
	for _, change := range last.Changes {
		if change.After != nil {
			if !slices.Contains(c.Objects, *change.After) {
				return false
			}
		} else if change.Before == nil || slices.ContainsFunc(c.Objects, func(o inkObject) bool { return o.ID == change.Before.ID }) {
			return false
		}
	}
	return true
}

type objectPatch struct {
	rejectedStep *rejectedTravel
	occupied     objectDelta
	firstIssue   string
	issue        string
	next         *objectCatalog
	args         string
	change       objectChange
	focus        int
}

// Some providers return ordinary prose even for required tools. Consume
// the existing pre-dispatch repair allowance only for a missing envelope.
// Do not extract arguments, echo untrusted output, retry a verdict, or
// widen the action scope. Well-formed but invalid calls still go through
// the normal task-specific validation.
func (s *session) objectProposal(ctx context.Context, sketch *inkStream, req llm.Request) ([]byte, error) {
	raw, err := s.proposal(ctx, req)
	deadline := errors.Is(err, context.DeadlineExceeded)
	if err != nil && !deadline || ctx.Err() != nil || sketch == nil || sketch.attempted || sketch.repairAttempted || json.Valid(raw) || len(req.Tools) != 1 || len(req.Messages) == 0 {
		return raw, err
	}
	sketch.repairAttempted = true
	sketch.recordProgress()
	if deadline {
		// No verdict was received. Ask about the exact same proposal, never
		// dispatch or substitute another operation on a transport failure.
		return s.proposal(ctx, req)
	}
	req.Messages = slices.Clone(req.Messages)
	req.Messages[0].Content += "\nNo usable structured response arrived. Nothing was executed. Call " + req.Tools[0].Name + " exactly once using its schema, without prose."
	return s.proposal(ctx, req)
}

// Reconsider an invalid proposal at most once. No tool, preview or
// display command has run here. The validator returns a constraint, never
// a chosen target, and never feeds model-generated calls back as history.
func (s *session) planObject(ctx context.Context, req llm.Request, task objectTask, sketch *inkStream) (objectPatch, error) {
	var firstIssue string
	var vetoed *objectPatch
	var blocked objectDelta
	var lastRejected *rejectedTravel
	var mismatch relationMismatch
	for {
		used := sketch.repairAttempted
		raw, err := s.objectProposal(ctx, sketch, req)
		if !used && sketch.repairAttempted {
			firstIssue = invalidProposal
		}
		if ctx.Err() != nil {
			return objectPatch{firstIssue: firstIssue}, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return objectPatch{firstIssue: firstIssue, issue: inferenceDeadline}, nil
		}
		if err != nil && !errors.Is(err, errDecisionProposal) {
			return objectPatch{firstIssue: firstIssue}, err
		}
		issue := invalidProposal
		var rejected *editPreview
		if err == nil {
			var result struct {
				Applied int `json:"already_applied"`
			}
			if task.allowApplied && firstIssue == "" && vetoed == nil && llm.DecodeProposal(raw, &result, "already_applied") && task.confirmedMember(result.Applied) {
				return objectPatch{firstIssue: firstIssue}, errAlreadyApplied
			}
			var patch objectPatch
			if task.plan.delegated {
				raw = task.bindStep(raw)
			}
			patch, issue = task.validatePatch(raw, sketch.grid)
			if issue == targetOccupied {
				lastRejected = patch.rejectedStep
			}
			if issue == targetOccupied && firstIssue == "" {
				// An occupied target grants no discretion to move elsewhere.
				// The sole repair is withdrawing the known extra copy and
				// translating the same member to that exact location.
				d := patch.occupied
				if task.recovery == nil || task.recovery.Added == nil || task.recovery.retire == "" || d.Cell == "" || !strings.EqualFold(d.Cell, task.recovery.Added.Cell) || d.ID <= 0 {
					return objectPatch{issue: targetOccupied, rejectedStep: lastRejected}, nil
				}
				blocked = d
			}
			if issue == "" {
				if blocked.ID != 0 && !patch.fillsVacatedCell(blocked) {
					return objectPatch{issue: targetOccupied, firstIssue: firstIssue, rejectedStep: lastRejected}, nil
				}
				if vetoed != nil && !vetoed.allowsRevision(patch) {
					return objectPatch{firstIssue: firstIssue, issue: firstIssue, rejectedStep: lastRejected}, nil
				}
				preview := task.preview(patch)
				used = sketch.repairAttempted
				issue = s.checkObject(ctx, task, preview, sketch, &mismatch)
				if !used && sketch.repairAttempted {
					firstIssue = unverifiedChange
				}
				if ctx.Err() != nil {
					return objectPatch{}, ctx.Err()
				}
				if issue == "" {
					patch.firstIssue = firstIssue
					return patch, nil
				}
				if issue == targetOccupied {
					// The veto references the requested occupied landmark, not
					// the substitute cell in the unexecuted preview.
					frame := task.recentFrame()
					from := preview.Changes[0].Before.Cell
					return objectPatch{firstIssue: firstIssue, issue: issue, rejectedStep: &rejectedTravel{from, frame.Cell, issue}}, nil
				}
				lastRejected = preview.rejectedTravel(issue)
				vetoed = &patch
				rejected = &preview
			}
		}
		if issue == invalidReference || issue == unverifiedChange || issue == inferenceDeadline || task.recovery == nil && rejected == nil && !task.plan.delegated || sketch.repairAttempted || sketch.attempted {
			return objectPatch{firstIssue: firstIssue, issue: issue, rejectedStep: lastRejected}, nil
		}
		firstIssue = issue
		reason := editIssueDetail(issue)
		switch issue {
		case invalidProposal:
			if task.plan.delegated {
				reason += " Use only source_cell and cell."
				break
			}
			reason += " Use only fields in the supplied schema. For a move to a named cell, use the original member's numeric id and the destination cell alone."
		case invalidReversal:
			reason += " Recheck which members may be restored. A full reversal restores every member."
		case targetOccupied:
			reason += " Only if correcting an unwanted addition, withdraw it and move the same original to its exact location. Never redirect to another destination."
		case noChange:
			if task.plan.delegated {
				reason += " For an authorized next step choose a different valid change from the current catalog."
			} else {
				reason += " Keep the exact requested goal. Report a blocked destination if applicable."
			}
		}
		sketch.repairAttempted = true
		sketch.recordProgress()
		req.Messages = slices.Clone(req.Messages)
		if rejected != nil {
			// The rejected proposal carries only measured attributes. Do
			// not echo any instructions, raw paths or private identifiers.
			var spatial *relationMismatch
			if len(mismatch.Edges) > 0 {
				spatial = &mismatch
				reason += " Check all required board edges against cell coordinates. Columns increase rightward and row numbers upward."
			}
			if mismatch.Reference != "" {
				spatial = &mismatch
				reason += " Recheck the reviewer's proposed relation against the request. The adjacent cell is measured from the stationary reference, not from the moving member. If that relation is required, use the moving member's id and that exact cell only. If uncertain decline."
			}
			feedback, _ := json.Marshal(struct {
				Mismatch *relationMismatch `json:"relation_mismatch,omitempty"`
				Input    json.RawMessage   `json:"task_input"`
				Rejected editPreview       `json:"rejected_change"`
			}{spatial, json.RawMessage(req.Messages[1].Content), rejected.inCellFrame()})
			req.Messages[1].Content = string(feedback)
			reason += " Choose a different valid change for the same request. Check variant, actor and displacement against the task's rules."
		}
		req.Messages[0].Content += "\n" + reason + " Nothing ran. Reconsider the same request once, using one edit_object call. Preserve the user’s requested target and operation. If still ambiguous, return {}."
	}
}

func (task objectTask) validatePatch(raw []byte, grid *tileGrid) (objectPatch, string) {
	c, text, recovery := task.catalog, task.plan.Request, task.recovery
	if task.plan.delegated {
		var step struct {
			Source      int    `json:"id"`
			Destination string `json:"cell"`
		}
		if !llm.DecodeProposal(raw, &step, "id", "cell") {
			return objectPatch{}, invalidProposal
		}
		if step.Source <= 0 || step.Destination == "" {
			return objectPatch{}, noTarget
		}
		recovery = nil
	} else if c.grid != nil {
		var report struct {
			ID   int    `json:"id"`
			Cell string `json:"blocked_cell"`
		}
		if llm.DecodeProposal(raw, &report, "id", "blocked_cell") && report.Cell != "" {
			// Bind the model's refusal to two distinct, unambiguous current
			// members. Apply the same literal reference checks as a move,
			// but never construct a dispatchable or reversible patch.
			occupant, ok := c.byCell(report.Cell)
			if !ok || occupant == report.ID {
				return objectPatch{}, invalidReference
			}
			placement, _ := json.Marshal(map[string]any{"id": report.ID, "cell": report.Cell})
			d, valid := c.decodeEdit(placement, text)
			if valid {
				if step := c.rejectedPlacement(d); step != nil {
					if source, ok := c.byCell(step.From); ok && source == report.ID && strings.EqualFold(step.To, report.Cell) {
						return objectPatch{rejectedStep: step}, targetOccupied
					}
				}
			}
			return objectPatch{}, invalidReference
		}
	}
	if changed := task.reversiblePaint(); len(changed) > 0 {
		var restoration struct {
			IDs []int `json:"restore_ids"`
		}
		if llm.DecodeProposal(raw, &restoration, "restore_ids") && restoration.IDs != nil {
			return task.restorePaint(restoration.IDs, changed)
		}
		// No blanket undo in a member-scoped palette correction.
		recovery = nil
	}
	d, ok := c.decodeCorrection(raw, text, recovery)
	if !ok {
		if llm.DecodeProposal(raw, &struct{}{}) {
			return objectPatch{}, noTarget
		}
		return objectPatch{}, invalidProposal
	}
	if d.ID != 0 {
		target := c
		if d.UndoPrevious && recovery != nil && recovery.Before != nil {
			target = recovery.Before
		}
		if !slices.ContainsFunc(target.Objects, func(o inkObject) bool { return o.ID == d.ID }) {
			return objectPatch{}, invalidReference
		}
	}
	next, args, change, issue := c.correctDelta(d, recovery)
	if issue == targetOccupied {
		return objectPatch{rejectedStep: c.rejectedPlacement(d)}, issue
	}
	if issue != "" {
		return objectPatch{}, issue
	}
	if grid != nil && len(grid.occupied) > 0 && change.retireInk == "" {
		var batch contourBatch
		if json.Unmarshal([]byte(args), &batch) != nil {
			return objectPatch{}, invalidGeometry
		}
		switch grid.checkMembers(batch.Strokes) {
		case "placement_occupied":
			// Use the resolved destination even for relative moves. The
			// occupied proposal never exposes geometry for dispatch.
			if change.translateInk && !change.undoPrevious && recovery != nil && recovery.Added != nil {
				if id, ok := next.byCell(recovery.Added.Cell); ok && id == d.ID {
					return objectPatch{occupied: objectDelta{ID: id, Cell: recovery.Added.Cell}, rejectedStep: c.rejectedPlacement(d)}, targetOccupied
				}
			}
			return objectPatch{rejectedStep: c.rejectedPlacement(d)}, targetOccupied
		case "":
		default:
			return objectPatch{}, invalidGeometry
		}
	}
	if task.plan.delegated && !change.translateInk {
		return objectPatch{}, wrongEffect
	}
	if d.Delete {
		d.ID = 0
	}
	return objectPatch{next: next, args: args, change: change, focus: d.ID}, ""
}

func (p objectPatch) fillsVacatedCell(d objectDelta) bool {
	if p.focus != d.ID || !p.change.translateInk || p.change.retireInk == "" || p.next == nil {
		return false
	}
	id, ok := p.next.byCell(d.Cell)
	return ok && id == d.ID
}
