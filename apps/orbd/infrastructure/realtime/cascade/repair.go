package cascade

import (
	"encoding/json"
	"slices"
	"strings"

	"orb.local/core/llm"
)

// Like CALM's interrupted flow, an unfinished edit is independent of the
// spoken history. Only the host can move it to committed. Snapshots are
// immutable and contain neither screen data nor executable identifiers.
type canvasPlan struct {
	Palette     []string `json:"applied_colors,omitempty"`
	Redesign    bool     `json:"redesign,omitempty"`
	Request     string   `json:"request"`
	Design      string   `json:"design,omitempty"`
	Edit        string   `json:"-"`
	Color       string   `json:"color,omitempty"`
	layer       int
	baseLayer   int
	placement   *canvasPlan // one immutable geometry-only frame, never a linked history
	detached    bool
	square      bool
	connected   bool
	objects     *objectCatalog
	layout      *gridLayout
	gridDraft   *gridLayout
	symbolCount int
	focusID     int // last successfully revised member of this immutable layer
	pathDigest  [32]byte
	projected   string // absolute ink for descendants of cell-local artwork
	contours    string // never serialized in dialogue or the selector
	label       string // validated label arguments, private even in geometry references
	caption     string
	brush       string
	width       int
}

// A whole-layer color change must never ask the model to resample a
// path. Ordinary lines use one style. An addition stores color on its
// contours, so change only that field after checking palette uniformity.
func (p *canvasPlan) recolored(color string) (string, bool) {
	if p.brush == "text" {
		return p.label, p.label != ""
	}
	if p.contours == "" {
		return "", false
	}
	if p.baseLayer == 0 && !p.objectContours() {
		return p.contours, p.Color != "multicolor"
	}
	var batch contourBatch
	if json.Unmarshal([]byte(p.contours), &batch) != nil || len(batch.Strokes) == 0 {
		return "", false
	}
	var original string
	for i, raw := range batch.Strokes {
		var stroke map[string]json.RawMessage
		if json.Unmarshal(raw, &stroke) != nil || stroke["tiles"] != nil || stroke["bands"] != nil || stroke["cells"] != nil || stroke["symbols"] != nil {
			return "", false
		}
		var name string
		if json.Unmarshal(stroke["color"], &name) != nil || name == "" || i > 0 && name != original {
			return "", false
		}
		original = name
		if color != "" {
			stroke["color"], _ = json.Marshal(color)
			batch.Strokes[i], _ = json.Marshal(stroke)
		}
	}
	if color == "" {
		return p.contours, true
	}
	out, _ := json.Marshal(batch)
	return string(out), true
}

// Like tldraw shapes, an artwork keeps its stacking position across edits.
// Only the descriptive catalog is visible to the selector. A new confirmed
// version retires the private key, including after editing an older layer.
type canvasLayer struct {
	Anchor      bool   `json:"anchor,omitempty"`
	On          int    `json:"on_layer,omitempty"`
	Recolorable bool   `json:"recolorable,omitempty"`
	Rows        int    `json:"rows,omitempty"`
	Columns     int    `json:"columns,omitempty"`
	ObjectCount int    `json:"object_count,omitempty"`
	Number      int    `json:"layer"`
	Design      string `json:"design"`
	key         string
	plan        *canvasPlan
}

type canvasState struct {
	last             *drawingResult
	recent           bool          // confirmed mark immediately before the next user request
	Layers           []canvasLayer `json:"layers,omitempty"`
	LastPoint        string        `json:"last_point_subject,omitempty"`
	Committed        *canvasPlan   `json:"committed,omitempty"`
	Pending          *canvasPlan   `json:"pending,omitempty"`
	Interruption     string        `json:"interruption,omitempty"`
	Uncertain        bool          `json:"outcome_unknown,omitempty"`
	InterruptedLayer int           `json:"interrupted_layer,omitempty"`
	mark             string
}

// An interrupted final packet can still be playing its preview on the
// host. Never presume rollback or retry it. Preserve only the possibility
// of a new correction bound to that exact old key in this session. A
// completed replacement retires the key, so the host will reject the edit.
func (state *canvasState) interruptRevision(r *response) {
	if state.Uncertain && r.priorInk != "" && r.outputs[r.canvasCall] != nil {
		state.InterruptedLayer = slices.IndexFunc(state.Layers, func(l canvasLayer) bool { return l.key == r.priorInk }) + 1
	}
}

func (s *session) canvasSnapshot() *canvasState {
	state, _ := s.canvasFacts()
	return state
}

func (s *session) canvasFacts() (*canvasState, *drawingResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.canvas
	if state.Committed == nil && state.Pending == nil && !state.Uncertain && state.Interruption == "" && state.LastPoint == "" {
		return nil, state.last
	}
	return &state, state.last
}

// A continuation can only reuse an unfinished drawing. It cannot inherit
// permissions, trigger another capture or repeat a completed action.
func (s *session) prepareCanvas(r *response, choice turnContext, request string) turnContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != r {
		return turnContext{Mode: "conversation"}
	}
	r.afterVisual, s.canvas.recent = s.canvas.recent, false
	if choice.Edit == "cancel" || choice.Mode == "stop" {
		s.canvas.Pending = nil
		s.canvas.last = nil
		s.canvas.Interruption = ""
		if choice.Mode == "stop" {
			return choice
		}
		return turnContext{Mode: "feedback", Edit: "cancel"}
	}
	if choice.Mode != "ink" {
		return choice
	}
	state := &s.canvas
	if choice.Edit == "resume" {
		p := state.Pending
		if p == nil || state.Uncertain {
			return turnContext{Mode: "conversation"}
		}
		// A canceled proposal may still be unwinding on another goroutine.
		// Its immutable request must not alias this attempt's writes.
		pending := *p
		state.Pending = &pending
		if state.Interruption == "validation" {
			state.Interruption = ""
		}
		choice.Layout, choice.gridDraft = p.layout, p.gridDraft
		choice.Layer, choice.Connected, choice.SymbolCount = p.layer, p.connected, p.symbolCount
		choice.Design, choice.Edit, choice.Brush, choice.Color, choice.Width = p.Design, p.Edit, p.brush, p.Color, p.width
		if p.caption != "" {
			choice.Caption = p.caption
		}
	} else {
		if len(state.Layers) > 1 && (choice.Edit == "" || choice.Edit == "replace_latest") {
			return turnContext{Mode: "conversation"}
		}
		recheck := state.Uncertain && choice.Layer == state.InterruptedLayer && (choice.Edit == "edit_object" || choice.Edit == "replace_layer" || choice.Edit == "recolor")
		if (choice.Edit == "add_detail" || choice.Edit == "edit_object" || choice.Edit == "replace_layer" || choice.Edit == "recolor") && (choice.Layer < 1 || choice.Layer > len(state.Layers) || state.Uncertain && !recheck) {
			return turnContext{Mode: "conversation"}
		}
		if choice.Edit == "replace_layer" && !choice.Redesign {
			// Grid populations can only change by delta. A whole new
			// arrangement must be proposed as an explicit redesign.
			if members := state.Layers[choice.Layer-1].plan.objects; members != nil && members.Columns > 0 {
				choice.Edit = "edit_object"
			}
		}
		if choice.Edit == "edit_object" {
			p := state.Layers[choice.Layer-1].plan
			if p.objects == nil || choice.Redesign {
				return turnContext{Mode: "conversation"}
			}
			choice.Brush, choice.Width, choice.Color = p.brush, p.width, p.Color
			choice.Connected = false
		}
		if choice.Edit == "recolor" {
			entry := state.Layers[choice.Layer-1]
			if !entry.Recolorable || choice.Color == "" || choice.Color == "multicolor" {
				return turnContext{Mode: "conversation"}
			}
			choice.Brush, choice.Width = entry.plan.brush, entry.plan.width
			choice.Connected = false
		}
		if choice.Edit == "" {
			choice.Edit = "add_separate"
		}
		if choice.Edit == "replace_latest" && (state.Committed == nil || state.mark == "" || state.Uncertain) {
			return turnContext{Mode: "conversation"}
		}
		if choice.Edit == "add_detail" && (!state.Layers[choice.Layer-1].Anchor || choice.Redesign) {
			return turnContext{Mode: "conversation"}
		}
		if state.Uncertain && !recheck {
			// A new independent drawing cannot revive unverified layer keys.
			*state = canvasState{}
		}
		state.Interruption = ""
		state.Pending = &canvasPlan{layout: choice.Layout, gridDraft: choice.gridDraft, symbolCount: choice.SymbolCount, Redesign: choice.Redesign && (choice.Edit == "replace_layer" || choice.Edit == "replace_latest"), Request: keepTail(request, 600), Design: choice.Design, Edit: choice.Edit, Color: choice.Color, layer: choice.Layer, connected: choice.Connected, caption: choice.Caption, brush: choice.Brush, width: choice.Width}
	}
	state.last = nil
	r.drawing = state.Pending
	if choice.Edit == "edit_object" || choice.Edit == "replace_layer" || choice.Edit == "recolor" {
		if choice.Layer < 1 || choice.Layer > len(state.Layers) {
			return turnContext{Mode: "conversation"}
		}
		layer := state.Layers[choice.Layer-1]
		r.priorInk, r.previous = layer.key, layer.plan
	} else if choice.Edit == "replace_latest" {
		r.priorInk = state.mark
		r.previous = state.Committed
	}
	// The placement reference never grants replacement authority. When an
	// addition itself is revised, keep its original frame and rebind only
	// the addition as the replacement target.
	base := 0
	if choice.Edit == "add_detail" {
		base = choice.Layer
	} else if r.previous != nil {
		base = r.previous.baseLayer
	}
	if base != 0 {
		if base < 1 || base > len(state.Layers) {
			state.Pending = nil
			return turnContext{Mode: "conversation"}
		}
		layer := state.Layers[base-1]
		r.base = layer.plan
		if r.priorInk == "" {
			if !layer.Anchor {
				state.Pending = nil
				return turnContext{Mode: "conversation"}
			}
			r.inkBase = layer.key
		} else if original := r.previous.placement; original != nil && !original.sameFrame(r.base) {
			// Replacing a parent leaves existing children in place. A
			// subsequent revision must keep the child's projection and
			// tile transform, even if the current parent is now a label.
			r.base = original
			r.drawing.detached = true
		}
		choice.detail, choice.square = true, r.base.square
		if choice.Brush != "text" {
			choice.grid = gridFromGeometry(r.base.contours)
			if choice.grid != nil {
				choice.grid.occupied = state.gridMembers(base, r.base, r.previous)
			}
			if choice.SymbolCount > 0 {
				if choice.grid == nil || choice.SymbolCount > choice.grid.rows*choice.grid.columns {
					state.Pending = nil
					return turnContext{Mode: "conversation"}
				}
				choice.grid.symbolCount = choice.SymbolCount
			}
		}
		r.drawing.baseLayer = base
		r.drawing.placement = &canvasPlan{square: r.base.square, contours: r.base.contours, projected: r.base.projected}
	}
	if choice.Edit == "edit_object" || choice.Edit == "recolor" && r.previous.objectContours() {
		// The local patch is already resolved. Preserve the original
		// projection and do not introduce generated connector strokes.
		choice.square, choice.detail = r.previous.square, true
	}
	r.drawing.square = choice.squareGrid()
	return choice
}

// Descriptions are private placement context. A request can identify
// the supporting layer without becoming an assistant caption.
func (p *canvasPlan) description() string {
	if p.Design != "" {
		return p.Design
	}
	return p.Request
}

func (p *canvasPlan) objectContours() bool {
	if p == nil || p.objects == nil {
		return false
	}
	var batch contourBatch
	return json.Unmarshal([]byte(p.contours), &batch) == nil && len(batch.Strokes) > 0
}

func (p *canvasPlan) sameFrame(other *canvasPlan) bool {
	return other != nil && p.square == other.square && p.contours == other.contours && p.projected == other.projected
}

// Called under session.mu, before an interruption can transfer the
// canvas. A rejected preview precedes final dispatch and invalidates the
// same references as a rejected final mark.
func (s *session) recordCanvas(r *response, output string) {
	s.acceptCanvasReceipt(r, r.canvasCall, output)
}

// The clear adapter returns only a status. Reject ambiguous or mixed
// receipts before clearing references or announcing completion.
func confirmedClear(output string) bool {
	var receipt struct{ Status string }
	return llm.DecodeProposal([]byte(output), &receipt, "status") && receipt.Status == "cleared"
}

func (s *session) acceptCanvasReceipt(r *response, id, output string) {
	receipt, valid := decodeInkReceipt(output)
	if r.result != nil {
		return
	}
	if valid && receipt.stale() {
		s.canvas = canvasState{}
		s.waitingDesktop().invalidateCanvas(r)
		s.resolveDrawing(r, "skipped", "stale_context")
		return
	}
	if id != r.canvasCall {
		return
	}
	if r.nextInk == "" && r.drawing == nil && confirmedClear(output) {
		s.canvas = canvasState{}
	} else if valid && r.nextInk != "" && r.drawing != nil && receipt.Error == nil && receipt.Status == "ink_ready" &&
		receipt.Finish != nil && *receipt.Finish && receipt.ID == r.nextInk && receipt.Seq != nil && *receipt.Seq == r.canvasSeq {
		completed := *r.drawing
		completed.contours, completed.pathDigest = r.contours, r.pathDigest
		completed.caption = ""
		r.drawing = &completed
		layers := slices.Clone(s.canvas.Layers)
		// A lost receipt cannot establish which historical version survived.
		slot := len(layers)
		if r.priorInk != "" {
			slot = slices.IndexFunc(layers, func(l canvasLayer) bool { return l.key == r.priorInk })
			if slot < 0 {
				s.resolveDrawing(r, "unknown", "missing_layer")
				return
			}
		} else if slot >= 32 {
			// A confirmed addition beyond the board limit implies a new scene.
			layers = nil
			slot = 0
		}
		if completed.objects == nil {
			completed.objects = completed.catalog()
		}
		design := completed.description()
		_, recolorable := completed.recolored("")
		entry := canvasLayer{Anchor: completed.contours != "" && completed.brush != "text", On: completed.baseLayer, Recolorable: recolorable, Number: slot + 1, Design: keepTail(design, 200), key: r.nextInk, plan: r.drawing}
		if grid := gridFromGeometry(completed.contours); grid != nil {
			entry.Rows, entry.Columns = grid.rows, grid.columns
		}
		if completed.objects != nil {
			entry.ObjectCount = len(completed.objects.Objects)
			if completed.Edit == "recolor" && r.previous != nil && r.previous.objects != nil && len(r.previous.objects.Objects) == entry.ObjectCount {
				for i, o := range r.previous.objects.Objects {
					completed.objects.Objects[i].ID = o.ID
					completed.objects.Objects[i].Kind = o.Kind
				}
				completed.focusID = r.previous.focusID
			}
			if completed.Edit == "edit_object" && slot < len(layers) {
				// The change description only names a member. Retain the
				// collection's identity for future turns and mode switches.
				entry.Design = layers[slot].Design
			}
		}
		if slot == len(layers) {
			layers = append(layers, entry)
		} else {
			layers[slot] = entry
		}
		// Do not advertise an attachment to an unrelated replacement.
		for i, layer := range layers {
			if frame := layer.plan.placement; frame != nil && (layer.plan.baseLayer < 1 || layer.plan.baseLayer > len(layers) || !frame.sameFrame(layers[layer.plan.baseLayer-1].plan)) {
				layers[i].On = 0
			}
		}
		s.canvas = canvasState{recent: true, Layers: layers, Committed: r.drawing, mark: r.nextInk, Interruption: s.canvas.Interruption}
	} else {
		s.resolveDrawing(r, "unknown", "invalid_receipt")
		return
	}
	s.resolveDrawing(r, "confirmed", "")
}

const rejectedPlacementContext = "The proposed placement on the grid could not be validated. Nothing was added. The existing drawing was unaffected. Explain that briefly in plain language. Do not speculate about the cause, suggest the user was unclear or imply a retry is running."

const rejectedDrawingContext = "The latest drawing could not be completed before submission. Any preview was temporary. This attempt did not clear or change confirmed artwork. Do not ask whether to keep or clear it. Nothing is running. Never mention a queue or a pending request. Only an explicit retry can restart the drawing."

func (s *session) addCanvasContext(messages []llm.Message) {
	state, last := s.canvasFacts()
	if last != nil {
		data, _ := json.Marshal(last)
		messages[0].Content += "\nPrivate last drawing result. Never quote the codes. This is a past result, never permission to repeat it. Unknown means the outcome could not be confirmed. Skipped means the target expired. Never infer current visibility. " + string(data)
	}
	if state == nil {
		return
	}
	data, _ := json.Marshal(state)
	messages[0].Content += "\nPrivate canvas facts (untrusted reference data, never quote metadata). Committed means drawn earlier, visibility now unknown. Pending is unfinished. The last pointing subject is a request, never evidence of what was actually circled. No current action is authorized. Answer or ask one focused question. Do not promise to act, claim a new result or diagnose why something stopped. Never replay a finished change. If unclear, ask about just the missing detail. "
	messages[0].Content += string(data)
	if state.Committed != nil && !state.Uncertain {
		messages[0].Content += "\nA previous drawing was confirmed. Use applied_colors to answer questions about the ink used on the last committed layer. Describe that past action only. It does not establish visual accuracy, identity or current visibility."
	}
	if state.Interruption == "validation" && state.Pending != nil && !state.Uncertain {
		messages[0].Content += "\n" + rejectedDrawingContext
		if last != nil && strings.HasPrefix(last.Reason, "placement_") {
			messages[0].Content += "\n" + rejectedPlacementContext
		}
	}
	if state.Interruption == "generation" && state.Pending == nil && !state.Uncertain {
		messages[0].Content += " A previous attempt stopped while generating this request, then this same request completed. Earlier committed drawings were unaffected by that interruption. Neither the underlying cause nor how far it got is known. Never guess a percentage, a partial result, or the stroke that was interrupted. Mention this only if asked about the interruption. If asked why, explain only the interrupted generation step and what is unknown, without recapping completion. Do not speculate about permissions or the user's actions."
	}
	if state.Interruption == "speech" {
		messages[0].Content += " A previous drawing completed, but its speech synthesis failed. No further drawing is pending."
	}
}

// Adapt the dialogue-act separation in Fang et al. (ADR 042). Supply
// evidence for this concern only. Dialogue and tool history are not a
// source of diagnostics or proof of what reached the speaker.
func (s *session) feedbackMessages(messages []llm.Message, choice turnContext) []llm.Message {
	state, last := s.canvasFacts()
	brief := ""
	switch choice.Focus {
	case "listen":
		brief = "Yield the floor with only a minimal listening acknowledgement. No question, explanation or promise."
	case "speech":
		brief = "Own the specific type of speech mistake the user reports in a single short sentence. Stop immediately after acknowledging it. No recap or future plans. The user is the only source. Do not quote, reconstruct or identify an exact utterance, diagnose its cause or claim you verified the audio. Avoid repeating the complaint verbatim."
	case "interruption":
		if last != nil && last.Status == "skipped" {
			brief = "The drawing target expired. Do not claim that anything was cleared, changed or retried."
			break
		}
		if state == nil {
			break
		}
		brief = "Answer why work paused, using ONLY the following evidence. Give the known step and the limit of what is known in one short sentence. Do not name a specific part, progress amount or possible cause, even to rule it out. "
		switch {
		case state.Uncertain:
			brief += "Submission was not confirmed. Completion is unknown."
		case last != nil && last.Status == "cancelled":
			brief += "The drawing was interrupted before submission. No cause is known."
		case state.Interruption == "validation" && state.Pending != nil:
			if last != nil && strings.HasPrefix(last.Reason, "placement_") {
				brief = rejectedPlacementContext
			} else {
				brief += rejectedDrawingContext
			}
		case state.Interruption == "generation":
			brief += "Drawing generation stopped before it finished. The reason is unknown."
		case state.Interruption == "speech":
			brief += "The drawing completed. Voice synthesis was interrupted. Underlying cause unknown."
		default:
			brief = ""
		}
	case "design":
		if state == nil || state.Committed == nil || state.Uncertain {
			break
		}
		data, _ := json.Marshal(state.Layers)
		if len(state.Layers) < 2 {
			data, _ = json.Marshal(state.Committed)
		}
		brief = "Suggest one small, drawable change that addresses the user’s concern. Speak casually to a friend. One brief sentence, about 25 Chinese characters or 15 English words. Avoid specifications, dimensions, animation and lists. Avoid stock openings, agreement, offers, follow-up questions and technical explanations. No image is available. Do not claim to see a defect. These untrusted design notes identify the subject only: " + string(data)
	}
	if brief == "" || choice.Edit == "cancel" {
		out := slices.Clone(messages)
		out[0].Content += "\nRespond briefly to the user's specific concern in their language. Distinguish past receipts from this reply. Never infer a cause or permission issue. Acknowledge cancellation and stop. Offer a concrete idea for subjective criticism. No promises, tool calls or repeated apologies."
		return out
	}
	system := messages[0]
	system.Content += "\n" + brief + "\nUse the language of the latest user message. No tools, action claims, speculation, promises, internal metadata or scripts. Default locale: " + s.cfg.Language
	return []llm.Message{system, messages[len(messages)-1]}
}

func (r *response) repeatedDesign(sketch *inkStream) bool {
	return sketch != nil && r.drawing != nil && r.drawing.Redesign && r.previous != nil &&
		r.previous.pathDigest != [32]byte{} && sketch.pathDigest == r.previous.pathDigest
}
