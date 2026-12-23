package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

const twoChanges = `{"op":"plan_edits","changes":[{"old":"first","text":"1st"},{"old":"second","text":"2nd"}]}`

func viewReceipt(doc string, line int) string {
	status := "observed"
	if line > 0 {
		status = "edit_verified"
	}
	var choices []lineChoice
	for _, v := range strings.Split(doc, "\n") {
		choices = append(choices, lineChoice{v})
	}
	data, _ := json.Marshal(map[string]any{
		"status": status, "app": "Editor", "edit_lines": map[string]any{"choices": choices},
		"items": []map[string]any{{"role": "AXTextArea", "label": "body", "value": doc, "focused": true, "range_editable": true, "last_edit_line": line}},
	})
	return string(data)
}

func editableTool() realtime.Tool {
	return realtime.Tool{Name: "computer_step", Parameters: map[string]any{"properties": map[string]any{"op": map[string]any{"enum": []string{"observe", "replace"}}}}}
}

func planTurn() []llm.Message {
	return []llm.Message{
		{Role: "user", Content: "Revise both lines."},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "view", Name: "computer_step", Arguments: `{"op":"observe"}`}}},
		{Role: "tool", ToolCallID: "view", Content: viewReceipt("first\nsecond", 0)},
	}
}

func TestOfferPlanOnlyForEditableView(t *testing.T) {
	turn := planTurn()
	req := llm.Request{Tools: []llm.Tool{llm.Tool(editableTool())}}
	if offerPlan(&req, turn, 1) != nil {
		t.Fatal("over budget")
	}
	if offerPlan(&req, turn, 2) == nil || len(req.Tools) != 1 || req.Tools[0].Parameters["properties"].(map[string]any)["changes"] == nil {
		t.Fatal("no plan")
	}

	for _, request := range []turnContext{{Mode: "inspect"}, {Mode: "control", Constraints: realtime.DesktopConstraints{KeyboardOnly: true}}, {Mode: "guide"}} {
		restricted := llm.Request{Tools: []llm.Tool{llm.Tool(windowTool(editableTool(), request))}}
		if offerPlan(&restricted, turn, 6) != nil {
			t.Error(request)
		}
	}
	for _, extra := range []string{`"truncated":true`, `"read_only":true`, `"visual_only":true`, `"insert_only":true`} {
		bad := planTurn()
		bad[2].Content = strings.Replace(bad[2].Content, `"focused":true`, `"focused":true,`+extra, 1)
		if currentEditor(bad) != nil {
			t.Error(extra)
		}
	}
}

func TestPrepareWholePlanBeforeAnyInput(t *testing.T) {
	v := currentEditor(planTurn())
	call := llm.ToolCall{ID: "first-edit", Name: "computer_step", Arguments: twoChanges}
	valid, _ := v.prepare(call, 2)
	over, _ := v.prepare(call, 1)
	if valid == nil || over != nil || !planProposal(call) {
		t.Fatal("plan eligibility")
	}
	for _, bad := range []string{
		twoChanges + "{}",
		strings.Replace(twoChanges, "plan_edits", "replace", 1),
		strings.Replace(twoChanges, `"changes"`, `"key":"save","changes"`, 1),
		strings.Replace(twoChanges, `"2nd"`, `"2nd","target":1`, 1),
		strings.Replace(twoChanges, "2nd", "second", 1),
		strings.Replace(twoChanges, "2nd", strings.Repeat("中", 121), 1),
		strings.Replace(twoChanges, "2nd", "two\u2028lines", 1),
		strings.Replace(twoChanges, "2nd", `one\ntwo`, 1),
		strings.Replace(twoChanges, "1st", "second place", 1),
		strings.Replace(twoChanges, "second", "first", 1),
		strings.Replace(twoChanges, "first", "fir", 1),
		`{"op":"plan_edits","changes":[{"old":"first","text":"ok"}]}`,
	} {
		call.Arguments = bad
		if plan, why := v.prepare(call, 6); plan != nil || why == "" {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestContinueOnlyWithExactReadback(t *testing.T) {
	for _, tc := range []struct{ old, new string }{
		{"", ""},
		{"Editor", "Browser"},
		{"body", "other"},
		{"1st", "other"},
		{`"old":"second"`, `"old":"changed"`},
		{`"last_edit_line":1`, `"last_edit_line":2`},
		{`"focused":true`, `"focused":false`},
		{"edit_verified", "input_delivered"},
		{`"app"`, `"expired":true,"app"`},
		{`"app"`, `"dialog":true,"app"`},
		{`"app"`, `"error":"no","app"`},
	} {
		turn := planTurn()
		p, _ := currentEditor(turn).prepare(llm.ToolCall{ID: "edit1", Name: "computer_step", Arguments: twoChanges}, 6)
		readback := strings.ReplaceAll(viewReceipt("1st\nsecond", 1), tc.old, tc.new)
		turn = append(turn, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{p.pending[0].call}}, llm.Message{Role: "tool", ToolCallID: "edit1", Content: readback})
		if p.advance(turn) != (tc.old == "") {
			t.Errorf("%v", tc)
		}
	}
}

func TestPlannedReplacementsAreOrdinaryReviewedCallsV2(t *testing.T) {
	for _, tc := range []struct{ name, receipt string }{
		{"complete", viewReceipt("1st\nsecond", 1)},
		{"drift", viewReceipt("1st\nsecond\nmore", 1)},
		{"refusal", `{"error":"declined_or_expired"}`},
		{"stale", `{"error":"stale_context: input skipped"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{
				{{ToolCalls: []llm.ToolCall{{ID: "edit1", Name: "computer_step", Arguments: twoChanges}}}},
				{{Text: "Review the draft.", Done: true}},
			}}
			p := NewCustom(plannerFixture{model, "control"}, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{editableTool()}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("Revise both lines."); err != nil {
				t.Fatal(err)
			}

			send := func(args, result string) string {
				t.Helper()
				ev := waitEvent(t, s, realtime.ToolCall)
				if ev.Tool != "computer_step" || ev.Arguments != args {
					t.Fatal(ev)
				}
				if err := s.RespondTool(ev.CallID, result); err != nil {
					t.Fatal(err)
				}
				return ev.CallID
			}
			send(`{"op":"prime"}`, viewReceipt("first\nsecond", 0))
			id := send(`{"op":"replace","old":"first","text":"1st"}`, tc.receipt)
			want := 1
			if tc.name == "stale" {
				if id == send(`{"op":"observe"}`, viewReceipt("changed\nsecond", 0)) {
					t.Fatal("reused the rejected edit ID")
				}
				want = 2
			}
			if tc.name == "complete" {
				if id == send(`{"op":"replace","old":"second","text":"2nd"}`, viewReceipt("1st\n2nd", 2)) {
					t.Fatal("reused ID")
				}
				want = 2
			}
			waitEvent(t, s, realtime.ResponseDone)
			if tc.name == "drift" {
				// A tool-free explanation may not continue the invalidated plan.
				req := model.requests()
				if len(req) != 2 || len(req[1].Tools) > 0 || req[1].WindowPreview != nil {
					t.Fatal("drift gained an action or new observation")
				}
				want = 2
			}
			if n := len(model.requests()); n != want {
				t.Fatalf("got %d planner calls, want %d", n, want)
			}
		})
	}
}

func TestRejectWholeInvalidPlanAndRetryOnce(t *testing.T) {
	for _, calls := range [][]llm.ToolCall{
		{{ID: "a", Name: "computer_step", Arguments: strings.Replace(twoChanges, "2nd", strings.Repeat("a", 121), 1)}},
		{{ID: "a", Name: "computer_step", Arguments: twoChanges}, {ID: "b", Name: "computer_step", Arguments: `{"op":"key","key":"save"}`}},
	} {
		model := &scriptModel{script: [][]llm.Delta{{{ToolCalls: calls}}, {{ToolCalls: calls}}}}
		p := NewCustom(plannerFixture{model, "control"}, &fakeEar{}, fakeSpeech{})
		defer p.Close()
		s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{editableTool()}})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		if err := s.SendText("Revise both lines."); err != nil {
			t.Fatal(err)
		}
		prime := waitEvent(t, s, realtime.ToolCall)
		if prime.Arguments != `{"op":"prime"}` {
			t.Fatal(prime)
		}
		if err := s.RespondTool(prime.CallID, viewReceipt("first\nsecond", 0)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, s, realtime.ResponseDone)
		if len(model.requests()) != 2 {
			t.Fatal("invalid plan loop")
		}
	}
}

func TestPlanCannotCrossTurnOrUseEarlierCall(t *testing.T) {
	for _, test := range []string{"new user", "wrong call", "repeated ID", "different operation"} {
		turn := planTurn()
		p, _ := currentEditor(turn).prepare(llm.ToolCall{ID: "edit1", Name: "computer_step", Arguments: twoChanges}, 6)
		call := p.pending[0].call
		switch test {
		case "new user":
			turn = append(turn, llm.Message{Role: "user", Content: "Wait"})
		case "wrong call":
			call.ID = "other"
		case "repeated ID":
			turn[2].ToolCallID = call.ID
		case "different operation":
			call.Arguments = `{"op":"observe"}`
		}
		turn = append(turn, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{call}}, llm.Message{Role: "tool", ToolCallID: call.ID, Content: viewReceipt("1st\nsecond", 1)})
		if p.advance(turn) {
			t.Error(test)
		}
	}
}
