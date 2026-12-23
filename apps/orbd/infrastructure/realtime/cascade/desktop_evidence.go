package cascade

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

// Like Codex's paired function outputs, report a separate fact for each
// attempted step. Skydive's local dispatch status is distinct from the
// effect on screen (ADR 048). Only protocol vocabulary crosses into the
// independent reviewer or the next conversation turn.
type desktopFact struct {
	OutputUnavailable bool                      `json:"output_unavailable,omitempty"`
	Key               string                    `json:"key,omitempty"`
	Operation         string                    `json:"operation"`
	Outcome           string                    `json:"outcome"`
	Failure           *protocol.ComputerFailure `json:"failure,omitempty"`
}

func (r desktopReceipt) fact() desktopFact {
	f := desktopFact{Outcome: "unconfirmed", Operation: "unknown"}
	switch r.step.Op {
	case "observe", "prime", "open_app", "click", "double_click", "right_click", "key", "drag", "scroll_down", "scroll_up",
		"type", "replace", "select_text", "highlight", "circle", "arrow", "clear", "note", "stop", "record", "snapshot", "ink":
		f.Operation = r.step.Op
	}
	if r.step.Op == "key" {
		switch r.step.Key {
		case "return", "save", "next_app", "undo":
			f.Key = r.step.Key
		}
	}
	// This host result is emitted after input dispatch, even if the
	// subsequent read failed. Only an independent view can prove which
	// application is now in front.
	if r.result.Failure == nil && r.result.Status == "" && r.result.Error == "window_changed_after_input: verify before continuing" {
		f.Outcome = "delivered_view_lost"
		return f
	}
	if r.result.Error != "" || r.result.Failure != nil {
		if failure := r.result.Failure; failure != nil && failure.Valid() && r.result.Status == "" {
			f.Failure = failure
		}
		f.Outcome = "error"
		return f
	}
	switch {
	case f.Key == "save" && r.result.Status == protocol.ChangeMarkCleared:
		f.Outcome = "change_indicator_cleared"
	case r.edited() && r.step.Op == "type":
		f.Outcome = "typed_text_verified"
	case r.edited():
		f.Outcome = "edit_verified"
	case captureReceipt(r.call, r.result.Status) != "":
		f.Outcome = "capture_saved"
	case strings.HasPrefix(r.result.Status, "input_delivered but no visible change"):
		f.Outcome = "delivered_no_visible_change"
	case strings.HasPrefix(r.result.Status, "input_delivered"):
		f.Outcome = "input_delivered"
	case r.step.Op == "observe" && r.result.Status == "observed":
		f.Outcome = "observed"
	case r.step.Op == "open_app" && r.result.Status == "app_frontmost":
		f.Outcome = "app_frontmost"
	}
	if f.Key == "return" && (f.Outcome == "delivered_no_visible_change" || f.Outcome == "input_delivered") {
		f.OutputUnavailable = r.result.OutputUnavailable
	}
	return f
}

func (facts readbackEvidence) hiddenSubmission() bool {
	for _, f := range facts.Steps {
		if f.OutputUnavailable {
			return true
		}
	}
	return false
}

// A retry uses the same calls and results. The planner's action instructions
// and older conversation history are unnecessary when explaining a blocked
// operation. Keep the actual request and the exact order of the receipts.
// No previous parameters, arbitrary host text, screenshots or labels.
func (s *session) readout(ctx context.Context, req llm.Request, event func(realtime.EventKind, string), speak func(string) error, desktop bool, views *windowHistory, retry bool) (llm.Message, error) {
	turn := currentToolTurn(req.Messages)
	if len(turn) >= 3 {
		last, ok := pairedReceipt(turn[len(turn)-2], turn[len(turn)-1])
		facts := readbackFacts(req, "")
		if ok && (last.result.Error != "" && last.result.Failure != nil || facts.hiddenSubmission()) {
			data, _ := json.Marshal(struct {
				Request  string           `json:"request"`
				Evidence readbackEvidence `json:"evidence"`
			}{turn[0].Content, facts})
			prompt := desktopReport
			if facts.hiddenSubmission() {
				prompt = "In one short sentence in the user's language, start with the furthest confirmed step and include the remaining uncertainty. Do not recap the task or list observations. output_unavailable means the output of the submitted line is hidden even after a successful observation. Distinguish confirmed submission from an unknown effect. Do not claim execution, completion or failure of the underlying work. Use only the ordered evidence. No actions, internal codes, suggested resubmissions or promises."
			}
			if retry {
				prompt += " The preceding answer was unavailable or unsupported. Answer afresh in a single sentence that identifies the limiting step and what is still unknown or undone."
			}
			report := llm.Request{Messages: []llm.Message{{Role: "system", Content: prompt}, {Role: "user", Content: string(data)}}, MaxTokens: req.MaxTokens}
			return s.streamResponse(ctx, report, event, speak, true, &windowHistory{}, nil, deliveryGate{facts: &facts, allowRevision: !retry})
		}
	}
	return s.streamResponse(ctx, req, event, speak, desktop, views, nil, deliveryGate{allowRevision: !retry})
}

const desktopReport = `Give one short spoken sentence answering the current request in the user's language using only the ordered step outcomes. Explain the specific known obstacle in plain terms, its consequence for the requested work, and any useful verified progress. Keep individual operations distinct. Report the material failure even when an earlier observation succeeded. A blocked step did not run. Distinguish a field limitation from a permission decision. No record of permission denial means no basis to diagnose one. A text echo confirms typed text only, and a delivered key only confirms local dispatch. Neither establishes any downstream effect or output. A failed observation cannot negate a prior dispatch. Do not infer completion or non-execution of the larger task from a lack of visibility. Give a practical next step only if supported. A missing observation cannot settle an earlier action. Treat the request as context only. No new actions, promises, speculation, raw codes or internal records.`

// Never record the draft, tool arguments or the user's request. A stale
// completion cannot attribute an error to a replacement response.
func (s *session) traceDesktop(ctx context.Context, issue string) {
	if s.provider == nil || s.provider.TraceDraft == nil || ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	current := s.active
	s.mu.Unlock()
	if current != nil && ctx.Err() == nil {
		s.provider.TraceDraft(current.id, issue)
	}
}

// A suggested replacement consumes the existing narration retry. It has
// no action capability, and the verifier only sees the replacement and
// the paired facts. Never use a suggestion as its own proof.
func (s *session) checkedReadback(ctx context.Context, facts readbackEvidence, allowRevision bool) (string, error) {
	var proposal *string
	if allowRevision && !facts.Navigation && !facts.Question && len(facts.Steps) > 0 {
		proposal = new(string)
	}
	ok, err := s.judgeReadback(ctx, facts, proposal)
	if err != nil {
		s.traceDesktop(ctx, "desktop_invalid_review")
	} else if !ok {
		s.traceDesktop(ctx, "desktop_withheld")
	}
	if err != nil || ok {
		if ok && err == nil {
			return facts.Draft, nil
		}
		return "", err
	}
	if proposal == nil || *proposal == "" {
		return "", nil
	}
	facts.Draft = *proposal
	// Do not carry a quote that was removed in the correction.
	original := facts.Mentions
	facts.Mentions = nil
	for _, m := range original {
		if !exactMention(*proposal, m.Value) {
			m.Value = ""
		}
		if !exactMention(*proposal, m.Label) {
			m.Label = ""
		}
		parts := m.Parts
		m.Parts = nil
		for _, part := range parts {
			if exactMention(*proposal, part) {
				m.Parts = append(m.Parts, part)
			}
		}
		if m.Label != "" || m.Value != "" || len(m.Parts) > 0 {
			facts.Mentions = append(facts.Mentions, m)
		}
	}
	ok, err = s.reviewReadback(ctx, facts)
	if err != nil || !ok {
		s.traceDesktop(ctx, "desktop_readout_failed")
		return "", errMissingReadout
	}
	return *proposal, nil
}

// As for drawingLine, accept a short spoken statement only. The entire
// correction must survive projection to speech, including qualifications.
func validRevision(line string) bool {
	if line == "" || !utf8.ValidString(line) || privateOutput(line) || strings.ContainsAny(line, "{}<>[]") || strings.IndexFunc(line, unicode.IsControl) >= 0 {
		return false
	}
	_, note := realtime.StageCaption(line)
	return note == ""
}

// Retain provenance without sending the independent reviewer any new
// window text. Each record belongs to one control in the current frame.
// A fragment is weaker than the whole label. A field value must match
// completely, so an abbreviation or a substring cannot certify a value.
type draftMention struct {
	Label    string   `json:"label,omitempty"`
	Parts    []string `json:"label_parts,omitempty"`
	Value    string   `json:"value,omitempty"`
	Empty    bool     `json:"empty,omitempty"`
	ReadOnly bool     `json:"read_only,omitempty"`
}

func visibleMentions(draft, raw string) []draftMention {
	var view struct {
		Items []struct {
			Role, Label, Value string
			Truncated, Empty   bool
			ReadOnly           bool `json:"read_only"`
		}
	}
	if draft == "" || json.Unmarshal([]byte(raw), &view) != nil {
		return nil
	}
	var out []draftMention
	for _, it := range view.Items {
		if it.Role == "AXSecureTextField" {
			continue
		}
		m := draftMention{}
		if exactMention(draft, it.Label) {
			m.Label = it.Label
		} else {
			for _, part := range strings.Fields(it.Label) {
				if exactMention(draft, part) {
					m.Parts = append(m.Parts, part)
				}
			}
		}
		if !it.Truncated && exactMention(draft, it.Value) {
			m.Value = it.Value
		}
		if m.Label != "" || len(m.Parts) > 0 || m.Value != "" {
			m.Empty, m.ReadOnly = it.Empty && !it.Truncated && it.Value == "", it.ReadOnly
			out = append(out, m)
		}
	}
	return out
}

// Do not turn part of a longer identifier into corroboration. Scripts
// without mandatory spaces can place prose directly next to an identifier.
func exactMention(draft, value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	isID := func(r rune) bool { return unicode.Is(unicode.Latin, r) || unicode.IsDigit(r) || r == '_' }
	first, _ := utf8.DecodeRuneInString(value)
	last, _ := utf8.DecodeLastRuneInString(value)
	for {
		left, right, found := strings.Cut(draft, value)
		if !found {
			return false
		}
		before, _ := utf8.DecodeLastRuneInString(left)
		after, _ := utf8.DecodeRuneInString(right)
		if !(isID(first) && isID(before)) && !(isID(last) && isID(after)) {
			return true
		}
		draft = right
	}
}
