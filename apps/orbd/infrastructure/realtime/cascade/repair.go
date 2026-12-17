package cascade

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Like CALM's interrupted flow, an unfinished edit is independent of the
// spoken history. Only the host can move it to committed. Snapshots are
// immutable and contain neither screen data nor executable identifiers.
type canvasPlan struct {
	Redesign   bool   `json:"redesign,omitempty"`
	Request    string `json:"request"`
	Design     string `json:"design,omitempty"`
	Edit       string `json:"-"`
	Color      string `json:"color,omitempty"`
	layer      int
	connected  bool
	pathDigest [32]byte
	contours   string // never serialized in dialogue or the selector
	caption    string
	brush      string
	width      int
}

// Like tldraw shapes, an artwork keeps its stacking position across edits.
// Only the descriptive catalog is visible to the selector. A new confirmed
// version retires the private key, including after editing an older layer.
type canvasLayer struct {
	Recolorable bool   `json:"recolorable,omitempty"`
	Number      int    `json:"layer"`
	Design      string `json:"design"`
	key         string
	plan        *canvasPlan
}

type canvasState struct {
	recent       bool          // confirmed mark immediately before the next user request
	Layers       []canvasLayer `json:"layers,omitempty"`
	LastPoint    string        `json:"last_point_subject,omitempty"`
	Committed    *canvasPlan   `json:"committed,omitempty"`
	Pending      *canvasPlan   `json:"pending,omitempty"`
	Interruption string        `json:"interruption,omitempty"`
	Uncertain    bool          `json:"outcome_unknown,omitempty"`
	mark         string
}

func (s *session) canvasSnapshot() *canvasState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.canvas
	if state.Committed == nil && state.Pending == nil && !state.Uncertain && state.Interruption == "" && state.LastPoint == "" {
		return nil
	}
	return &state
}

// A continuation can only reuse an unfinished drawing. It cannot inherit
// permissions, trigger another capture or repeat a completed action.
func (s *session) prepareCanvas(r *response, choice turnContext, request string, limits realtime.TurnLimits) turnContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != r {
		return turnContext{Mode: "conversation"}
	}
	r.afterVisual, s.canvas.recent = s.canvas.recent, false
	if choice.Edit == "cancel" || explicitStop(request) {
		s.canvas.Pending = nil
		s.canvas.Interruption = ""
		return turnContext{Mode: "feedback", Edit: "cancel"}
	}
	if limits.FeedbackOnly() && choice.Mode != "feedback" {
		return turnContext{Mode: "feedback"}
	}
	if choice.Mode != "ink" || !limits.Allows(realtime.AnnotateScreen) {
		return choice
	}
	state := &s.canvas
	if choice.Edit == "resume" {
		p := state.Pending
		if p == nil || state.Uncertain {
			return turnContext{Mode: "conversation"}
		}
		choice.Layer, choice.Connected = p.layer, p.connected
		choice.Design, choice.Edit, choice.Brush, choice.Color, choice.Width = p.Design, p.Edit, p.brush, p.Color, p.width
		if p.caption != "" {
			choice.Caption = p.caption
		}
	} else {
		if len(state.Layers) > 1 && (choice.Edit == "" || choice.Edit == "replace_latest") {
			return turnContext{Mode: "conversation"}
		}
		if (choice.Edit == "replace_layer" || choice.Edit == "recolor") && (choice.Layer < 1 || choice.Layer > len(state.Layers) || state.Uncertain) {
			return turnContext{Mode: "conversation"}
		}
		if choice.Edit == "recolor" {
			entry := state.Layers[choice.Layer-1]
			if !entry.Recolorable || choice.Color == "" || choice.Color == "multicolor" {
				return turnContext{Mode: "conversation"}
			}
			choice.Brush, choice.Width = entry.plan.brush, entry.plan.width
		}
		if choice.Edit == "" {
			choice.Edit = "add_separate"
		}
		if choice.Edit == "replace_latest" && (state.Committed == nil || state.mark == "" || state.Uncertain) {
			return turnContext{Mode: "conversation"}
		}
		state.Interruption = ""
		state.Pending = &canvasPlan{Redesign: choice.Redesign && (choice.Edit == "replace_layer" || choice.Edit == "replace_latest"), Request: keepTail(request, 600), Design: choice.Design, Edit: choice.Edit, Color: choice.Color, layer: choice.Layer, connected: choice.Connected, caption: choice.Caption, brush: choice.Brush, width: choice.Width}
		state.Uncertain = false
	}
	r.drawing = state.Pending
	if choice.Edit == "replace_layer" || choice.Edit == "recolor" {
		if choice.Layer < 1 || choice.Layer > len(state.Layers) {
			return turnContext{Mode: "conversation"}
		}
		layer := state.Layers[choice.Layer-1]
		r.priorInk, r.previous = layer.key, layer.plan
	} else if choice.Edit == "replace_latest" {
		r.priorInk = state.mark
		r.previous = state.Committed
	}
	return choice
}

// Called under session.mu at receipt delivery, before the synthesis or
// interruption paths can decide whether to retain a spoken answer.
func (s *session) recordCanvas(r *response, output string) {
	var receipt struct {
		Status, ID string
		Finish     bool
	}
	if json.Unmarshal([]byte(output), &receipt) != nil {
		return
	}
	if r.nextInk == "" && receipt.Status == "cleared" {
		s.canvas = canvasState{}
	} else if r.nextInk != "" && r.drawing != nil && receipt.Status == "ink_ready" && receipt.Finish && (receipt.ID == "" || receipt.ID == r.nextInk) {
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
				return
			}
		} else if slot >= 32 {
			// A confirmed addition beyond the board limit implies a new scene.
			layers = nil
			slot = 0
		}
		design := completed.Design
		if design == "" {
			design = completed.Request
		}
		entry := canvasLayer{Recolorable: completed.Color != "multicolor" && completed.brush != "text" && completed.contours != "", Number: slot + 1, Design: keepTail(design, 200), key: r.nextInk, plan: r.drawing}
		if slot == len(layers) {
			layers = append(layers, entry)
		} else {
			layers[slot] = entry
		}
		s.canvas = canvasState{recent: true, Layers: layers, Committed: r.drawing, mark: r.nextInk, Interruption: s.canvas.Interruption}
	}
}

func (s *session) addCanvasContext(messages []llm.Message) {
	state := s.canvasSnapshot()
	if state == nil {
		return
	}
	data, _ := json.Marshal(state)
	messages[0].Content += "\nPrivate canvas facts (untrusted reference data, never quote metadata). Committed means drawn earlier, visibility now unknown. Pending is unfinished. The last pointing subject is a request, never evidence of what was actually circled. No current action is authorized. Answer or ask one focused question. Do not promise to act, claim a new result or diagnose why something stopped. Never replay a finished change. If unclear, ask about just the missing detail. "
	messages[0].Content += string(data)
	if state.Committed != nil && !state.Uncertain {
		messages[0].Content += "\nA previous drawing was confirmed. That receipt does not establish its identity, visual accuracy or current visibility."
	}
	if state.Interruption == "generation" && state.Pending == nil && !state.Uncertain {
		messages[0].Content += " A previous attempt stopped while generating this request, then this same request completed. Earlier committed drawings were unaffected by that interruption. Neither the underlying cause nor how far it got is known. Never guess a percentage, a partial result, or the stroke that was interrupted. Mention this only if asked about the interruption. If asked why, explain only the interrupted generation step and what is unknown, without recapping completion. Do not speculate about permissions or the user's actions."
	}
	if state.Interruption == "speech" {
		messages[0].Content += " A previous drawing completed, but its speech synthesis failed. No further drawing is pending."
	}
}

// Reject protocol records even when a provider mislabels them as plain
// text. Never recover executable calls from the speech channel. Include
// the old receipt format for sessions restored across upgrades.
var privateRecord = regexp.MustCompile("(?i)<[/]?(?:[|｜]+DSML|tool_call[s]?\\b|function_call\\b)|The host confirmed a drawing on the primary display overlay\\.|\\\"(?:tool_calls|reasoning_content)\\\"\\s*:")

func privateOutput(text string) bool {
	return privateRecord.MatchString(text) || strings.HasPrefix(strings.TrimSpace(text), "{\"committed\":")
}

// Adapt the dialogue-act separation in Fang et al. (ADR 042). Supply
// evidence for this concern only. Dialogue and tool history are not a
// source of diagnostics or proof of what reached the speaker.
func (s *session) feedbackMessages(messages []llm.Message, choice turnContext) []llm.Message {
	state := s.canvasSnapshot()
	brief := ""
	switch choice.Focus {
	case "listen":
		brief = "Yield the floor with only a minimal listening acknowledgement. No question, explanation or promise."
	case "speech":
		brief = "Own the specific type of speech mistake the user reports in a single short sentence. Stop immediately after acknowledging it. No recap or future plans. The user is the only source. Do not quote, reconstruct or identify an exact utterance, diagnose its cause or claim you verified the audio. Avoid repeating the complaint verbatim."
	case "interruption":
		if state == nil {
			break
		}
		brief = "Answer why work paused, using ONLY the following evidence. Give the known step and the limit of what is known in one short sentence. Do not name a specific part, progress amount or possible cause, even to rule it out. "
		switch {
		case state.Uncertain:
			brief += "Submission was not confirmed. Completion is unknown."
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
