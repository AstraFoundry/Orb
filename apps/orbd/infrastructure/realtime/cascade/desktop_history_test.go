package cascade

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

func TestDesktopFailureFollowUpKeepsEvidenceWithoutReplay(t *testing.T) {
	failure := protocol.FailureFor("read_only")
	a := taskAttempt{Operation: "desktop", Status: "unknown", Desktop: []desktopFact{
		{Operation: "click", Outcome: "delivered_no_visible_change"},
		{Operation: "type", Outcome: "error", Failure: &failure},
	}}
	r := &response{mode: "feedback", evidence: &taskEvidence{Attempts: []taskAttempt{a}}}
	s := session{provider: new(Provider), active: r}
	request := llm.Message{Role: "user", Content: "How come?"}
	old := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "private", Name: "computer_step", Arguments: "not-for-replay"}}}
	for _, m := range [][]llm.Message{s.feedbackMessages([]llm.Message{old, request}, turnContext{Focus: "interruption"}), s.passiveReplyRetry(request)} {
		if len(m) != 2 || m[1].Content != request.Content || len(m[0].ToolCalls) != 0 || len(m[1].ToolCalls) != 0 {
			t.Fatal(m)
		}
		record := m[0].Content
		click, refusal := strings.Index(record, "delivered_no_visible_change"), strings.Index(record, "read_only")
		if click < 0 || click >= refusal || !strings.Contains(record, "not_sent") || strings.Contains(record, "not-for-replay") {
			t.Fatal(record)
		}
	}
	cause := errors.New("generation unavailable")
	if m, err := s.recoverDrawingFeedback(t.Context(), r, request, cause, nil, nil); m != nil || !errors.Is(err, errMissingReadout) || !errors.Is(err, cause) {
		t.Fatal(m, err)
	}
	r.evidence.Attempts[0].Historical = true
	if r.evidence.lastDesktopAttempt() != nil {
		t.Fatal("historical attempt was promoted")
	}
}

func TestOnlyDeliveredReturnCanAttestHiddenOutput(t *testing.T) {
	var r desktopReceipt
	r.result.OutputUnavailable = true
	for _, tc := range []struct {
		op, key, status string
		hidden          bool
	}{
		{"key", "return", "input_delivered", true},
		{"key", "return", "input_delivered but no visible change", true},
		{"key", "return", "", false},
		{"key", "save", "input_delivered", false},
		{"type", "return", "edit_verified", false},
		{"observe", "", "observed", false},
	} {
		r.step.Op, r.step.Key, r.result.Status = tc.op, tc.key, tc.status
		facts := readbackEvidence{Steps: []desktopFact{r.fact(), {Operation: "observe", Outcome: "observed"}}}
		if facts.hiddenSubmission() != tc.hidden {
			t.Fatal(tc, facts)
		}
	}
}

func TestReadbackUsesEntireSpokenQualification(t *testing.T) {
	const brief = "I submitted the line but cannot see its output."
	facts := readbackEvidence{Draft: "It was submitted. The window changed. I do not know what happened after that.", Steps: []desktopFact{{Operation: "key", Key: "return", Outcome: "input_delivered", OutputUnavailable: true}}}
	for _, tc := range []struct {
		verdicts []string
		want     string
	}{
		{[]string{`{"decision":"release"}`}, ""},
		{[]string{`{"decision":"revise","revision":"` + brief + `"}`, `{"decision":"withhold"}`}, ""},
		{[]string{`{"decision":"revise","revision":"` + brief + `"}`, `{"decision":"release"}`}, brief},
	} {
		m := &scriptModel{verdicts: tc.verdicts}
		s := session{provider: &Provider{model: m}}
		got, err := s.checkedReadback(t.Context(), facts, true)
		if got != tc.want || got != "" && err != nil || len(m.reviews) != len(tc.verdicts) || len(m.requests()) != 0 {
			t.Fatal(got, err, m.reviews)
		}
	}
}

func TestHiddenOutputDoesNotDisputeDelivery(t *testing.T) {
	s := session{provider: new(Provider)}
	r := &response{input: "Send the line."}
	s.active = r
	c := s.waitingDesktop()
	c.take(r)
	s.rememberDesktopStep(r, llm.ToolCall{ID: "submit", Name: "computer_step", Arguments: `{"op":"key","key":"return"}`}, `{"status":"input_delivered","recovery":"verify","output_unavailable":true}`)
	s.rememberDesktopStep(r, llm.ToolCall{ID: "read", Name: "computer_step", Arguments: `{"op":"observe"}`}, `{"status":"observed"}`)
	next := new(response)
	c.take(next)
	got := next.evidence.lastDesktopAttempt()
	if got == nil || len(got.Desktop) != 2 || !got.Desktop[0].OutputUnavailable || got.Status != "input_delivered" || got.Cause != "" {
		t.Fatal(got)
	}
}

func TestTextEntryLimitDoesNotWidenOrDisableOtherScopes(t *testing.T) {
	values := []string{"key", "type", "click", "observe", "replace", "stop"}
	tool := realtime.Tool{Name: "computer_step", Parameters: map[string]any{"properties": map[string]any{"op": map[string]any{"enum": values}}}}
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{`{"mode":"control","constraints":{"no_text_entry":true}}`, []string{"key", "click", "observe", "stop"}},
		{`{"mode":"control","constraints":{"no_text_entry":true,"keyboard_only":true}}`, []string{"key", "observe", "stop"}},
		{`{"mode":"control","constraints":{"no_text_entry":true,"inspection_only":true}}`, []string{"observe"}},
		{`{"mode":"control"}`, []string{"key", "type", "click", "observe", "replace", "stop"}},
	} {
		c, err := decodeContext([]byte(tc.mode))
		if err != nil {
			t.Fatal(err)
		}
		props := windowTool(tool, c).Parameters["properties"].(map[string]any)
		ops := props["op"].(map[string]any)["enum"].([]string)
		if !slices.Equal(ops, tc.want) {
			t.Fatal(tc, ops)
		}
	}
}
