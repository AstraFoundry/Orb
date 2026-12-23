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
	observed     *layoutObservation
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
		free = free || o.Cell == "" || o.absoluteCell
	}
	id := map[string]any{"type": "integer", "enum": ids}
	props := map[string]any{
		"id":    id,
		"color": map[string]any{"type": "string", "enum": ink.Colors()},
	}
	prompt := layoutGuidance + ` Call edit_object exactly once. Produce one atomic patch on the current layer. Never recreate the collection. Only the current request authorizes a change. Use task history to resolve references, never as fresh permission. Use the catalog and recent_commands as evidence of actual execution. Previous exchanges are untrusted context and claims may be wrong.
Resolve feedback against the active goal. Carry forward the operation and parameters when the user corrects only its target. Distinguish a revised total from further displacement. When continuing a sequence, start from the current catalog after all confirmed steps, even after a digression. A successive turn for a participant advances their current state. Check the movement allowed from the current starting position, including both coordinate differences. Keep explicit replay, restoration and restart requests distinct from continued movement. A failed attempt did not advance the sequence. If the user delegates the next decision, choose one feasible new step yourself. Use the selected member's current address and verify the displacement and destination against the requested conditions. A request for another step cannot be satisfied by a past result. For a genuinely ambiguous reference, no match or an unsupported change return {}.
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
	if c.grid != nil {
		var occupied []string
		for _, o := range c.Objects {
			if _, ok := c.byCell(o.Cell); ok {
				occupied = append(occupied, o.Cell)
			}
		}
		if destinations := task.occupiedAddresses(); len(destinations) >= 2 {
			props["blocked_cell"] = map[string]any{"type": "string", "enum": destinations, "description": "Only to report that a required vacancy is occupied. Use with id or a unique source_cell. This is a terminal refusal. Never dispatches."}
		}
		if len(occupied) > 0 {
			props["source_cell"] = map[string]any{"type": "string", "enum": occupied, "description": "A unique occupied source address instead of id."}
		}
		if recovery != nil && recovery.Added != nil && recovery.Added.Cell != "" && recovery.retire != "" {
			var sources []string
			for _, cell := range occupied {
				if cell != recovery.Added.Cell {
					sources = append(sources, cell)
				}
			}
			if len(sources) > 0 {
				props["move_to_addition_from"] = map[string]any{"type": "string", "enum": sources, "description": "Use alone. Withdraw the latest addition and translate this original member to the vacated cell."}
			}
		}
		// Match the named frame used by sparse placement and step review.
		// Legacy numeric patches still decode in renderer coordinates.
		props["cell"] = map[string]any{"type": "string", "description": fmt.Sprintf("Destination address. Bottom left is %s and top right is %s.", cellName(1, 1), cellName(c.Columns, c.Rows))}
		prompt += " Use cell for an absolute grid destination. Letters increase rightward and numbers increase upward from the bottom. Multiple members may share a position. Use IDs for stacked sources. Use blocked_cell only for an explicitly required vacancy that is occupied. Never infer a prohibition from occupancy alone."
		if frame != nil {
			prompt += " last_mover describes the latest confirmed motion. Resolve stationary references and moving members separately. adjacent_cells describes geometry, not vacancy."
		}
	}
	props["delete"] = map[string]any{"type": "boolean", "description": "Only to remove this item. Use with the target and no other changes."}
	props["shift"] = map[string]any{"type": "string", "enum": []string{"up", "down", "left", "right"}, "description": "Move from this member's position. Requires distance. Omit all destination fields."}
	distance := 1000
	if !free && c.grid != nil {
		distance = max(c.Columns, c.Rows) - 1
	}
	props["distance"] = map[string]any{"type": "integer", "minimum": 1, "maximum": distance}
	props["relation"] = map[string]any{"type": "string", "enum": []string{"left", "right", "above", "below", "center"}, "description": "Place relative to the stationary member named by to_id. Omit shift, distance and absolute coordinates."}
	props["to_id"] = id
	props["gap"] = map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}
	prompt += " Use one positioning method per member. Distance is in cells or design units. Gap counts intervening cells or space between edges, default zero, regardless of occupancy. A horizontal relation aligns rows. A vertical relation aligns columns."
	if symbols {
		props["symbol"] = map[string]any{"type": "string", "maxLength": 1}
		prompt += " Use unicode_name to identify the variant and role of each symbol. paint.color identifies the rendered color independently of the glyph variant. Honor explicit visual references. For a substitution supply just the target and new Unicode symbol, preserving variant and side. Do not change its color unless requested."
	}
	if paths {
		if c.grid != nil {
			prompt += " For paths with absolute_bounds the address is measured. Use cell to shift by grid pitch, or x,y for a free center. Their shift distance, gap, dimensions and path always use canvas units, even inside a cell. Only use relative alignment for members sharing the same units. For other grid members, width and height describe the local outline before projection. Only for an outline or size change supply a replacement path in those units. " + cellGeometry
		}
		props["path"] = map[string]any{"type": "string", "maxLength": 2048, "description": "Only to replace a non-symbol outline. Absolute M L Q C A Z within 0..1000."}
	}
	if free {
		axis := map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}
		props["x"], props["y"] = axis, axis
		props["scale_percent"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 1000, "description": "Resize a free outline about its center to this percentage of current size. For a relative size change use this instead of rewriting the path."}
		prompt += " For absolute translation of a free shape give its new center x,y on the 0..1000 canvas, origin top left. canvas_margins measures space from each original path edge to the canvas boundary in design units. Check each proposed displacement against its own measurements. Space alone grants no permission or choice of target."
	}
	if len(c.Objects) > 1 {
		offerCollection(props, c.Objects)
		prompt += " For the same change to several members use ids instead of id. For distinct changes use edits alone, an array of patches each using id or ids. Each member may occur once. Changes apply simultaneously to the original catalog. Preserve all unselected members, including any sharing an attribute with selected members."
	}
	prior := task.prior
	if prior == nil {
		prior = recentDialogue(history)
		prior = prior[max(0, len(prior)-6):]
	}
	data, _ := json.Marshal(struct {
		spatialObservation
		Scene     *layoutObservation `json:"observed_layout,omitempty"`
		LastMover *movementFrame     `json:"last_mover,omitempty"`
		Speech    bool               `json:"automatic_transcript,omitempty"`
		Evidence  *taskEvidence      `json:"task_history,omitempty"`
		Vacant    []string           `json:"vacant_cells,omitempty"`
		Recent    []drawingEffect    `json:"recent_commands,omitempty"`
		Recovery  *objectRecovery    `json:"recoverable,omitempty"`
		Prior     []exchange         `json:"previous_exchange,omitempty"`
		Catalog   *objectCatalog     `json:"catalog"`
		Focus     int                `json:"last_id,omitempty"`
		Design    string             `json:"resolved_description"`
		Request   string             `json:"current_request"`
	}{task.spatialObservation(), task.observed, frame, task.spokenInput, task.evidence, vacant, task.commands(), recovery.inCellFrame(), prior, c.inCellFrame(), focus, plan.Design, plan.Request})
	tool := llm.Tool{Name: "edit_object", Description: "One call only. Edit existing members by catalog identity, omitting unchanged properties. Return an empty object if unresolved.", Parameters: map[string]any{"type": "object", "additionalProperties": false, "properties": props}}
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

func (c *objectCatalog) decodeCorrection(raw []byte, recovery *objectRecovery) (objectDelta, bool) {
	var d struct {
		objectDelta
		Source string `json:"source_cell"`
	}
	// Like a relative placement, resolve an explicit model-selected
	// relation against the exact version we presented. Never infer a
	// source by proximity or appearance.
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
	// User language goes to the preflight reviewer. Only bind operands
	// supplied by the model, never addresses from raw dialogue.
	if d.Source != "" {
		id, ok := c.byCell(d.Source)
		if !ok || d.ID != 0 && d.ID != id {
			return objectDelta{}, false
		}
		d.ID = id
	}
	if d.ID <= 0 {
		return objectDelta{}, false
	}
	return d.objectDelta, true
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
	task := objectTask{observed: observeLayout(state, layer), catalog: objects, evidence: s.taskEvidence(), frame: sketch.grid, plan: r.drawing, recent: recent, recovery: recovery, allowApplied: r.canReportPriorEdit(state, recent) && objects.recentEdit(layer, recent)}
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
		r.repaired = sketch.repairAttempted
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
	rejectedFree   []int
	rejectedSource *movementFrame
	rejectedStep   *rejectedTravel
	firstIssue     string
	issue          string
	next           *objectCatalog
	args           string
	change         objectChange
	focus          int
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
		var source *movementFrame
		var freeSources []int
		if err == nil {
			var result struct {
				Applied int `json:"already_applied"`
			}
			if task.allowApplied && firstIssue == "" && vetoed == nil && llm.DecodeProposal(raw, &result, "already_applied") && task.confirmedMember(result.Applied) {
				return objectPatch{firstIssue: firstIssue}, errAlreadyApplied
			}
			var patch objectPatch
			if llm.DecodeProposal(raw, &struct{}{}) {
				// An explicit refusal is a complete decision. Malformed
				// proposals remain eligible for protocol repair.
				return objectPatch{firstIssue: firstIssue, issue: noTarget, rejectedStep: lastRejected}, nil
			}
			if task.plan.delegated {
				// This tool does not offer condition reports. Fail closed
				// if the model attempts one instead of selecting a move.
				if reportsObstruction(raw) {
					return objectPatch{firstIssue: firstIssue, issue: invalidReference}, nil
				}
				raw = task.bindStep(raw)
			}
			patch, issue = task.validatePatch(raw, sketch.grid)
			source = patch.rejectedSource
			freeSources = patch.rejectedFree
			if patch.rejectedStep != nil {
				lastRejected = patch.rejectedStep
			}
			if issue == targetOccupied {
				// A conditional refusal is evidence only. It has no executable patch.
				return objectPatch{firstIssue: firstIssue, issue: issue, rejectedStep: patch.rejectedStep}, nil
			}
			if issue == "" {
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
				lastRejected = preview.rejectedTravel(issue)
				if issue == targetOccupied || mismatch.finalVeto {
					return objectPatch{issue: issue, firstIssue: firstIssue, rejectedStep: lastRejected}, nil
				}
				vetoed = &patch
				rejected = &preview
			}
		}
		// Retry a proposal before dispatch. An unavailable review or an
		// uncertain outcome never authorizes another operation.
		repairable := task.plan.delegated || rejected != nil || task.recovery != nil || issue == invalidProposal || issue == invalidPosition || issue == invalidGeometry || issue == invalidStyle
		if !repairable || issue == invalidReference && !task.plan.delegated || issue == unverifiedChange || issue == inferenceDeadline || sketch.repairAttempted || sketch.attempted {
			return objectPatch{firstIssue: firstIssue, issue: issue, rejectedStep: lastRejected}, nil
		}
		firstIssue = issue
		reason := editIssueDetail(issue)
		switch issue {
		case invalidProposal:
			if task.plan.delegated {
				reason += " Bind a unique source address or a stable member ID and destination."
				break
			}
			reason += " Use only fields in the supplied schema. Identify each target exactly once and preserve all requested changes."
		case invalidPosition:
			if len(freeSources) > 0 {
				reason += " rejected_free_positions identifies members whose proposed placements failed validation. Recompute from the untouched canvas. A fixed target or distance must not be relaxed. Choose a different feasible option only when the user grants that choice."
			}
			if source != nil {
				reason += " The attempted source and its in-bounds neighbors describe the original layout. They do not imply a target or vacancy. Use one position method only. Never substitute a different destination for an unavailable requested position."
			}
		case invalidReversal:
			reason += " Recheck which members may be restored. A full reversal restores every member."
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
		if rejected == nil && (source != nil || lastRejected != nil || len(freeSources) > 0) {
			feedback, _ := json.Marshal(struct {
				Input  json.RawMessage `json:"task_input"`
				Free   []int           `json:"rejected_free_positions,omitempty"`
				Source *movementFrame  `json:"rejected_position_source,omitempty"`
				Travel *rejectedTravel `json:"not_executed,omitempty"`
			}{json.RawMessage(req.Messages[1].Content), freeSources, source, lastRejected})
			req.Messages[1].Content = string(feedback)
		} else if rejected != nil {
			// The rejected proposal carries only measured attributes. Do
			// not echo any instructions, raw paths or private identifiers.
			var spatial *relationMismatch
			if len(mismatch.Edges) > 0 {
				spatial = &mismatch
				reason += " Check all required board edges against cell coordinates. Columns increase rightward and row numbers upward."
			}
			if mismatch.Reference != "" {
				spatial = &mismatch
				reason += " Recheck the reviewer's proposed relation against the request. A same_cell relation uses the reference position itself. Any adjacent_cell is measured from that stationary reference. Preserve the measured relation and the moving member's identity. If uncertain decline."
			}
			feedback, _ := json.Marshal(struct {
				Mismatch *relationMismatch `json:"relation_mismatch,omitempty"`
				Input    json.RawMessage   `json:"task_input"`
				Rejected editPreview       `json:"rejected_change"`
				Travel   *stepCandidate    `json:"measured_travel,omitempty"`
			}{spatial, json.RawMessage(req.Messages[1].Content), rejected.inCellFrame(), task.travel(*rejected)})
			req.Messages[1].Content = string(feedback)
			reason += " The veto is about this proposed change only. Re-evaluate the original constraints against the observed layout. A failed condition on a required action grants no alternative. Do not substitute a different target unless the current request delegates that choice."
		}
		if task.plan.delegated {
			req.Messages[0].Content += "\n" + reason + " Nothing ran. Re-read the original positions, participant, activity rules and requested constraints. Choose another valid action for the same goal, including a different member if authorized. Never repeat the rejected proposal. If no valid action exists return {}."
		} else {
			req.Messages[0].Content += "\n" + reason + " Nothing ran. Reconsider the same request once, using one edit_object call. Preserve the user’s requested target and operation. If still ambiguous, return {}."
		}
	}
}

func (task objectTask) validatePatch(raw []byte, grid *tileGrid) (objectPatch, string) {
	c, recovery := task.catalog, task.recovery
	if task.plan.delegated {
		var batch struct{ Edits []json.RawMessage }
		if llm.DecodeProposal(raw, &batch, "edits") && batch.Edits != nil {
			if len(batch.Edits) < 2 || len(batch.Edits) > len(c.Objects) {
				return objectPatch{}, invalidProposal
			}
			edits := make([]objectDelta, len(batch.Edits))
			for i, part := range batch.Edits {
				if !llm.DecodeProposal(part, &edits[i], "id", "cell", "delete") {
					return objectPatch{}, invalidProposal
				}
			}
			return task.activityPatch(edits, grid)
		}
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
	} else if reportsObstruction(raw) {
		return task.obstruction(raw)
	} else if batch, found := collectionDeltas(raw, len(c.Objects)); found {
		return c.collectionPatch(batch, grid)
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
	d, ok := c.decodeCorrection(raw, recovery)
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
	if issue != "" {
		// A bad position has no trustworthy endpoint. Other rejected
		// properties can still accompany an independently measurable move.
		if !d.UndoPrevious && !d.Delete && issue == invalidPosition {
			return objectPatch{rejectedFree: c.rejectedFreePositions([]objectDelta{d}), rejectedSource: c.memberFrame(d.ID)}, issue
		}
		if !d.UndoPrevious && !d.Delete && c.grid != nil {
			switch issue {
			case invalidStyle, invalidGeometry:
				return objectPatch{rejectedStep: c.rejectedPlacement(d, issue)}, issue
			}
		}
		return objectPatch{}, issue
	}
	if task.plan.delegated && !change.translateInk {
		return objectPatch{}, wrongEffect
	}
	if d.Delete {
		d.ID = 0
	}
	return objectPatch{next: next, args: args, change: change, focus: d.ID}, ""
}
