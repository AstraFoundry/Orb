package cascade

import (
	"context"
	"encoding/json"
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"strings"
	"testing"
)

const replaceBoth = `{"op":"plan_edits","draft":{"L2":"2nd","L1":"1st"}}`

func prepared(t *testing.T, v *editorView, args string) *editPlan {
	t.Helper()
	plan, why := v.prepare(llm.ToolCall{Name: "computer_step", ID: "proposal", Arguments: args}, desktopRounds)
	if plan == nil {
		t.Fatal(why)
	}
	return plan
}

func TestImmutableDraftSlots(t *testing.T) {
	turn := planTurn()
	v := currentEditor(turn)
	p := prepared(t, v, replaceBoth)
	if !p.rewrite || p.pending[0].line != 1 || p.pending[1].line != 2 {
		t.Fatal("draft order")
	}
	for _, invalid := range []string{
		strings.Replace(replaceBoth, "L1", "L0", 1),
		strings.Replace(replaceBoth, "L1", "L5", 1),
		strings.Replace(replaceBoth, "1st", `one\ntwo`, 1),
		strings.Replace(replaceBoth, "1st", strings.Repeat("a", 121), 1),
		strings.Replace(replaceBoth, `"draft"`, `"changes":[],"draft"`, 1),
		strings.Replace(replaceBoth, `"draft"`, `"key":"save","draft"`, 1),
	} {
		if bad, _ := v.prepare(llm.ToolCall{Name: "computer_step", ID: "x", Arguments: invalid}, 10); bad != nil {
			t.Errorf("accepted %s", invalid)
		}
	}
	v.Lines.Choices = v.Lines.Choices[:1]
	if bad, _ := v.prepare(llm.ToolCall{Name: "computer_step", ID: "x", Arguments: replaceBoth}, 10); bad != nil {
		t.Error("edited unavailable line")
	}
}

func TestCapacityUsesAvailableLinesAndRemainingSteps(t *testing.T) {
	turn := planTurn()
	turn[2].Content = viewReceipt("one\ntwo\nthree\nfour\nfive\nsix\nseven\neight", 0)
	req := llm.Request{Tools: []llm.Tool{llm.Tool(editableTool())}}
	v := offerPlan(&req, turn, desktopRounds)
	raw := `{"op":"plan_edits","draft":{"L1":"a","L2":"b","L3":"c","L4":"d","L5":"e","L6":"f","L7":"g","L8":"h"}}`
	if len(prepared(t, v, raw).pending) != 8 {
		t.Fatal("clipped plan")
	}
	if p, _ := v.prepare(llm.ToolCall{Name: "computer_step", ID: "x", Arguments: raw}, 7); p != nil {
		t.Fatal("exceeded budget")
	}
}

func TestReviewCannotChangeOrExtendDraft(t *testing.T) {
	v := currentEditor(planTurn())
	p := prepared(t, v, replaceBoth)
	for _, tc := range []struct{ arg, want string }{
		{`{"decision":"ready"}`, "1st"},
		{`{"decision":"amend","corrections":{"L1":"First"}}`, ""},
		{`{"decision":"amend","corrections":{"L3":"extra"}}`, ""},
		{`{"decision":"amend","corrections":{"L2":"new\nline"}}`, ""},
		{`{"decision":"ready","key":"save"}`, ""},
		{`{"decision":"incomplete"}`, ""},
		{`{"decision":"unrelated"}`, ""},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{ToolCalls: []llm.ToolCall{{ID: "check", Name: reviewDraft, Arguments: tc.arg}}, Done: true}}}}
		s := &session{provider: &Provider{model: m}}
		result, _ := s.reviewRewrite(t.Context(), "Change both.", v, p)
		req := m.requests()[0]
		if req.WindowPreview != nil || len(req.Messages) != 2 || len(req.Tools) != 1 || req.Tools[0].Name != reviewDraft || strings.Contains(req.Messages[0].Content, "1st") {
			t.Fatal("review leaked context")
		}
		if tc.want == "" {
			if result != nil {
				t.Fatal("accepted", tc.arg)
			}
			continue
		}
		var step struct{ Text string }
		if result == nil || json.Unmarshal([]byte(result.pending[0].call.Arguments), &step) != nil || step.Text != tc.want {
			t.Fatal("invalid correction", tc.arg)
		}
	}
}

func TestInterruptDuringReview(t *testing.T) {
	v := currentEditor(planTurn())
	p := prepared(t, v, replaceBoth)
	m := &blockingModel{started: make(chan struct{})}
	s := &session{provider: &Provider{model: m}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan *editPlan, 1)
	go func() { result, _ := s.reviewRewrite(ctx, "Edit both.", v, p); done <- result }()
	<-m.started
	cancel()
	if <-done != nil {
		t.Fatal("interrupted proposal escaped")
	}
}

func TestRepairHasNoOtherDesktopAuthority(t *testing.T) {
	for _, args := range []string{`{"op":"key","key":"save"}`, `{"op":"click","target":1}`, `{"op":"observe"}`} {
		call := func(id, proposal string) []llm.Delta {
			return []llm.Delta{{ToolCalls: []llm.ToolCall{{ID: id, Name: "computer_step", Arguments: proposal}}, Done: true}}
		}
		invalid := strings.Replace(replaceBoth, "L2", "L90", 1)
		m := &scriptModel{script: [][]llm.Delta{call("p1", invalid), call("p2", args)}}
		p := NewCustom(m, &fakeEar{}, fakeSpeech{})
		defer p.Close()
		s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{editableTool()}})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.SendText("Update both lines."); err != nil {
			t.Fatal(err)
		}
		prime := waitEvent(t, s, realtime.ToolCall)
		if err := s.RespondTool(prime.CallID, viewReceipt("first\nsecond", 0)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, s, realtime.ResponseDone)
		requests := m.requests()
		if len(requests) != 2 {
			t.Fatal("unexpected inference count", args)
		}
		retry := requests[1]
		if retry.WindowPreview != nil || len(retry.Tools) != 1 || retry.Messages[len(retry.Messages)-1].ToolCallID != "p1" {
			t.Fatal("missing paired refusal")
		}
		if props := retry.Tools[0].Parameters["properties"].(map[string]any); props["draft"] == nil || len(props) != 2 {
			t.Fatal("unexpected tools")
		}
	}
}
