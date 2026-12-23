package cascade

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
)

// These tests isolate orchestration and delivery. The scripted model's
// reviewer is not a semantic judge. Inspect real model answers separately.
func TestDesktopFailureNarrationAndReplanning(t *testing.T) {
	receipt := func(code string, stop bool) string {
		f := protocol.FailureFor(code)
		if stop {
			f.Recovery = "stop"
		}
		b, _ := json.Marshal(map[string]any{"failure": f, "error": "private diagnostic", "items": []map[string]any{{"id": 1, "label": "private label"}}})
		return string(b)
	}
	type step struct{ args, response string }
	const (
		read      = `{"op":"observe"}`
		view      = `{"status":"observed","app":"demo","items":[{"id":1,"role":"AXTextArea","focused":true}]}`
		click     = `{"op":"click","target":1}`
		enter     = `{"op":"type","text":"private value"}`
		targeted  = `{"op":"type","target":1,"text":"private value"}`
		unchanged = `{"status":"input_delivered but no visible change","app":"demo","items":[{"id":1,"role":"AXTextArea","focused":true}]}`
		verified  = `{"status":"edit_verified","app":"demo","items":[{"id":1,"role":"AXTextArea","focused":true}]}`
	)
	for _, tc := range []struct {
		name, request, answer string
		steps                 []step
		automatic, terminal   bool
	}{
		{"reproduction", "在当前终端创建并运行一个 Hello World 的 Python 程序。", "当前区域只读，输入被拦下了。程序还没运行。", []step{{read, view}, {enter, receipt("read_only", false)}, {click, unchanged}, {targeted, receipt("read_only", true)}}, false, true},
		{"different domain", "Add the return address in this form.", "The field was read-only, so the address was not entered.", []step{{read, view}, {enter, receipt("read_only", false)}, {click, unchanged}, {targeted, receipt("read_only", true)}}, false, true},
		{"confirmed retry", "Draft a note in the editor.", "The note is in the editor.", []step{{read, view}, {enter, receipt("focus_required", false)}, {click, unchanged}, {targeted, verified}}, false, false},
		{"ambiguous dispatch", "Add the booking reference to the itinerary.", "I cannot tell whether the text was entered.", []step{{read, view}, {enter, receipt("delivery_unknown", false)}, {read, receipt("no_accessible_window", true)}}, true, true},
		{"changed target", "Update the badge label.", "The label is updated in the field.", []step{{read, view}, {targeted, receipt("stale_context", false)}, {read, view}, {enter, verified}}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{}
			for i, step := range tc.steps {
				if i > 0 && tc.automatic && step.args == read {
					continue
				}
				m.script = append(m.script, []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "step" + strconv.Itoa(i), Arguments: step.args}}}})
			}
			if tc.terminal {
				// A provider may emit an empty or private first answer.
				m.script = append(m.script, []llm.Delta{{Text: `{"tool_calls":[]}`, Done: true}})
			}
			m.script = append(m.script, []llm.Delta{{Text: tc.answer, Done: true}})
			n := len(m.script)
			log := speechLog{lines: make(chan string, 12)}
			ear := &fakeEar{}
			p := NewCustom(plannerFixture{m, "control"}, ear, log)
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: tc.request}
			var calls int
			var shown string
			timeout := time.After(4 * time.Second)
			for {
				select {
				case <-timeout:
					t.Fatal("missing completion")
				case e, ok := <-s.Events():
					if !ok || e.Kind == realtime.Error || e.Interrupted {
						t.Fatal("failed turn", e.Kind, e.FailureStage)
					}
					switch e.Kind {
					case realtime.ToolCall:
						if calls >= len(tc.steps) || e.Tool != "computer_step" || e.Arguments != tc.steps[calls].args || shown != "" {
							t.Fatal("unexpected call or early speech", calls, e.Arguments, shown)
						}
						if err := s.RespondTool(e.CallID, tc.steps[calls].response); err != nil {
							t.Fatal(err)
						}
						calls++
					case realtime.ResponseText:
						shown += e.Text
					case realtime.ResponseDone:
						var spoken string
						for len(log.lines) > 0 {
							spoken += <-log.lines
						}
						req := m.requests()
						if calls != len(tc.steps) || len(req) != n || strings.ReplaceAll(spoken, " ", "") != strings.ReplaceAll(tc.answer, " ", "") || shown != tc.answer || len(m.reviews) != 1 {
							t.Fatalf("calls=%d requests=%d shown=%q spoken=%q", calls, len(req), shown, spoken)
						}
						var facts readbackEvidence
						payload := m.reviews[0].Messages[1].Content
						if json.Unmarshal([]byte(payload), &facts) != nil || strings.Contains(payload, "private") || len(facts.Steps) != calls || facts.Draft != tc.answer {
							t.Fatal("missing or unsafe review facts", payload)
						}
						if tc.terminal {
							for _, r := range req[n-2:] {
								if len(r.Tools) != 0 || r.WindowPreview != nil || len(r.Messages) != 2 || strings.Contains(r.Messages[1].Content, "private") {
									t.Fatal("readout gained authority or unrelated detail")
								}
							}
							if f := facts.Steps[len(facts.Steps)-1]; f.Failure == nil || facts.Unchanged || f.Outcome != "error" {
								t.Fatal("earlier action concealed failure", f)
							}
							if tc.automatic && facts.Steps[1].Failure.Delivery != "unknown" {
								t.Fatal("lost delivery uncertainty")
							}
						} else if !facts.Edit {
							t.Fatal("earlier failure concealed later edit")
						}
						return
					}
				}
			}
		})
	}
}

func TestDesktopFailureMemoryIsNonExecutable(t *testing.T) {
	s := session{provider: new(Provider)}
	r := &response{input: "private", actionPending: true}
	s.active = r
	d := s.waitingDesktop()
	d.take(r)
	f := protocol.FailureFor("read_only")
	data, _ := json.Marshal(map[string]any{"failure": f, "error": "private"})
	s.rememberDesktopStep(r, llm.ToolCall{ID: "private", Arguments: `{"op":"type","text":"private"}`}, string(data))
	s.rememberDesktop(r, "observed", "", "")
	next := new(response)
	d.take(next)
	if next.evidence == nil || len(next.evidence.Attempts) != 1 || r.actionPending || strings.Contains(next.evidence.context(), "private") {
		t.Fatal("missing or private failure context")
	}
	got := next.evidence.Attempts[0]
	if len(got.Desktop) != 1 || got.Desktop[0].Failure == nil || *got.Desktop[0].Failure != f || got.Desktop[0].Operation != "type" || got.Status != "failed" {
		t.Fatalf("lost dispatch cause %+v", got)
	}
}

func TestKeyboardInputIsDistinctFromEditableValue(t *testing.T) {
	c := turnContext{Mode: "control", Finish: "field"}
	for _, tc := range []struct {
		keyboard, focused, query bool
		op                       string
		allow                    bool
	}{
		{true, true, false, "type", true},
		{true, false, false, "type", false},
		{false, true, false, "type", false},
		{true, true, false, "replace", false},
		{true, true, true, "type", false},
		{true, true, false, "key", false},
	} {
		turn := readbackRequest("tab", "").Messages
		turn[2].Content = `{"status":"observed","items":[{"id":1,"role":"AXTextArea","read_only":true,"truncated":true,"focused":` + strconv.FormatBool(tc.focused) + `,"keyboard_input":` + strconv.FormatBool(tc.keyboard) + `}]}`
		c.Search = ""
		if tc.query {
			c.Search = "Example"
		}
		args := `{"op":"` + tc.op + `","text":"Example"}`
		if tc.op == "key" {
			args = `{"op":"key","key":"return"}`
		}
		if c.conflictsWithField(turn, llm.ToolCall{Name: "computer_step", Arguments: args}) == tc.allow {
			t.Fatal(tc)
		}
	}
}

func TestDesktopAttemptKeepsOrderedEffectsAndObservationFailure(t *testing.T) {
	s := session{provider: new(Provider)}
	r := &response{input: "private request"}
	s.active = r
	d := s.waitingDesktop()
	d.take(r)
	send := func(args, out string) {
		t.Helper()
		s.rememberDesktopStep(r, llm.ToolCall{ID: "private call", Name: "computer_step", Arguments: args}, out)
	}
	send(`{"op":"type","text":"private command"}`, `{"status":"edit_verified","items":[{"value":"private command"}]}`)
	before := r.evidence
	send(`{"op":"key","key":"return"}`, `{"status":"input_delivered: private receipt"}`)
	send(`{"op":"observe","query":"private search"}`, `{"error":"private diagnostic","failure":{"code":"no_match","delivery":"not_sent","recovery":"stop"}}`)
	next := new(response)
	d.take(next)
	if next.evidence == nil || len(next.evidence.Attempts) != 1 || len(before.Attempts[0].Desktop) != 1 {
		t.Fatal("step history disappeared or earlier snapshot mutated")
	}
	a := next.evidence.Attempts[0]
	if len(a.Desktop) != 3 || a.Desktop[0].Outcome != "typed_text_verified" || a.Desktop[1].Key != "return" || a.Desktop[1].Outcome != "input_delivered" || a.Desktop[2].Failure == nil || a.Desktop[2].Failure.Code != "no_match" || a.Cause != "no_match" {
		t.Fatal("later failure displaced earlier inputs", a)
	}
	if strings.Contains(next.evidence.passive().context(), "private") {
		t.Fatal("retained arguments, host text or private values")
	}
}

func TestDesktopReadbackMentionsAreCurrentAndPaired(t *testing.T) {
	req := readbackRequest("tab", "")
	req.Messages[1].ToolCalls[0].Arguments = `{"op":"observe"}`
	req.Messages[2].Content = `{"status":"observed","items":[
		{"label":"Gate","value":"B9","read_only":true},
		{"label":"Track","value":"M-13"},
		{"label":"private label","value":"other private data"},
		{"label":"Account","value":"private truncation","truncated":true},
		{"role":"AXSecureTextField","label":"Password","value":"protected"}
	]}`
	facts := readbackFacts(req, "Gate 是B9，Track 是 M-13。")
	if !facts.View || facts.Input || len(facts.Mentions) != 2 || facts.Mentions[0].Label != "Gate" || facts.Mentions[0].Value != "B9" || !facts.Mentions[0].ReadOnly || facts.Mentions[1].Label != "Track" || facts.Mentions[1].Value != "M-13" {
		t.Fatal("lost exact visible data", facts)
	}
	other := readbackFacts(req, "B90 XB9 B M-1 protected private truncation")
	for _, match := range other.Mentions {
		if match.Value != "" {
			t.Fatal("identifier prefix or unavailable value accepted", match)
		}
	}
	wrong := readbackFacts(req, "Track B9")
	for _, m := range wrong.Mentions {
		if m.Label != "" && m.Value != "" {
			t.Fatal("joined unrelated controls", m)
		}
	}
	next := readbackRequest("tab", "").Messages[1:]
	next[0].ToolCalls[0].ID = "later"
	next[1].ToolCallID = "later"
	next[1].Content = `{"status":"observed","items":[{"value":"C8"}]}`
	req.Messages = append(req.Messages, next...)
	if len(readbackFacts(req, "B9").Mentions) > 0 {
		t.Fatal("stale field corroborated a new draft")
	}
}

func TestDesktopRecoveryCannotReplayAnUnknownDispatch(t *testing.T) {
	const denied = `{"error":"private diagnostic","failure":{"code":"read_only","delivery":"not_sent","recovery":"stop"}}`
	const truthful = "The text was blocked because the destination is read-only."
	const fabricated = "I saved the changes."
	model := &scriptModel{script: [][]llm.Delta{
		{{Done: true, ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "edit", Arguments: `{"op":"type","text":"private payload"}`}}}},
		{{Done: true, Text: fabricated}},
		{{Done: true, Text: truthful}},
	}, verdicts: []string{`{"decision":"withhold"}`, `{"decision":"release"}`}}
	log := speechLog{lines: make(chan string, 6)}
	p := NewCustom(plannerFixture{model, "control"}, &fakeEar{}, log)
	defer p.Close()
	traces := make(chan string, 4)
	p.TraceDraft = func(_ string, issue string) { traces <- issue }
	s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Add the signature."); err != nil {
		t.Fatal(err)
	}
	step := waitEvent(t, s, realtime.ToolCall)
	if err := s.RespondTool(step.CallID, denied); err != nil {
		t.Fatal(err)
	}
	if text := waitEvent(t, s, realtime.ResponseText).Text; text != truthful {
		t.Fatal("wrong caption", text)
	}
	if waitEvent(t, s, realtime.ResponseDone).Interrupted || len(log.lines) != 1 || <-log.lines != truthful {
		t.Fatal("wrong speech")
	}
	if len(traces) != 1 || <-traces != "desktop_withheld" {
		t.Fatal("missing rejection trace")
	}
	req := model.requests()
	if len(req) != 3 || len(model.reviews) != 2 {
		t.Fatal("extra planner or missing review")
	}
	for _, q := range req[1:] {
		if len(q.Tools) > 0 || q.WindowPreview != nil || strings.Contains(q.Messages[1].Content, "private") || strings.Contains(q.Messages[1].Content, fabricated) {
			t.Fatal("readout gained authority or inherited a false claim")
		}
	}
}

func TestDesktopFilterRefreshBoundToOneObservation(t *testing.T) {
	const missed = `{"error":"private lookup","failure":{"code":"no_match","delivery":"not_sent","recovery":"observe"}}`
	for _, tc := range []struct{ name, output string }{
		{"found", `{"status":"observed","items":[{"label":"Capacity","value":"Three"}]}`},
		{"missed again", missed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{
				{{Done: true, ToolCalls: []llm.ToolCall{{ID: "lookup", Name: "computer_step", Arguments: `{"op":"observe","query":"Seats"}`}}}},
				{{Done: true, Text: "I checked the available view."}},
			}}
			p := NewCustom(plannerFixture{m, "inspect"}, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("How many seats are shown?"); err != nil {
				t.Fatal(err)
			}
			for i, out := range []string{missed, tc.output} {
				call := waitEvent(t, s, realtime.ToolCall)
				if i == 1 && call.Arguments != `{"op":"observe"}` {
					t.Fatal("repeated filter or performed input", call.Arguments)
				}
				if err := s.RespondTool(call.CallID, out); err != nil {
					t.Fatal(err)
				}
			}
			if waitEvent(t, s, realtime.ResponseDone).Interrupted {
				t.Fatal("lost readout")
			}
			if req := m.requests(); len(req) != 2 || len(req[1].Tools) != 0 || req[1].WindowPreview != nil {
				t.Fatal("unbounded refresh")
			}
		})
	}
}

func TestReadbackRevisionIsVerifiedWithoutReplay(t *testing.T) {
	const original = "The ranking has been published."
	const revised = "I couldn't enter the score because the field is read-only."
	const failure = `{"error":"private","failure":{"code":"read_only","delivery":"not_sent","recovery":"stop"}}`
	for _, tc := range []struct {
		name, correction, verification string
		accept                         bool
		checks                         int
	}{
		{"grounded", revised, `{"decision":"release"}`, true, 2},
		{"unsupported", revised, `{"decision":"withhold"}`, false, 2},
		{"recursive", revised, `{"decision":"revise","revision":"Another answer."}`, false, 2},
		{"claim copied", original, "", false, 1},
		{"protocol", `{"tool_calls":[]}`, "", false, 1},
		{"private", "<tool_call>", "", false, 1},
		{"clipped", strings.Repeat("x", 300), "", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			revision, _ := json.Marshal(map[string]string{"decision": "revise", "revision": tc.correction})
			m := &scriptModel{
				script: [][]llm.Delta{
					{{Done: true, ToolCalls: []llm.ToolCall{{ID: "score", Name: "computer_step", Arguments: `{"op":"type","text":"private"}`}}}},
					{{Done: true, Text: original}},
					{{Done: true}},
				},
				verdicts: []string{string(revision), tc.verification},
			}
			log := speechLog{lines: make(chan string, 6)}
			p := NewCustom(plannerFixture{m, "control"}, &fakeEar{}, log)
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("Update the rankings."); err != nil {
				t.Fatal(err)
			}
			var host int
			var shown string
			var failureSeen bool
			timeout := time.After(3 * time.Second)
			for {
				select {
				case <-timeout:
					t.Fatal("missing terminal response")
				case ev, ok := <-s.Events():
					if !ok {
						t.Fatal("unexpected close")
					}
					switch ev.Kind {
					case realtime.ToolCall:
						host++
						if host > 1 || ev.Tool != "computer_step" {
							t.Fatal("replayed", ev.Tool)
						}
						if err := s.RespondTool(ev.CallID, failure); err != nil {
							t.Fatal(err)
						}
					case realtime.ResponseText:
						shown += ev.Text
					case realtime.Error:
						failureSeen = true
					case realtime.ResponseDone:
						var spoken string
						for len(log.lines) > 0 {
							spoken += <-log.lines
						}
						want := ""
						if tc.accept {
							want = revised
						}
						if ev.Interrupted == tc.accept || failureSeen == tc.accept || shown != want || spoken != want || len(m.reviews) != tc.checks || host != 1 {
							t.Fatalf("unverified or missing output %q/%q checks=%d", shown, spoken, len(m.reviews))
						}
						if tc.checks == 2 {
							if len(m.requests()) != 2 || len(m.reviews[1].Tools) != 1 || m.reviews[1].Tools[0].Name != readbackTool || m.reviews[1].WindowPreview != nil || strings.Contains(m.reviews[1].Messages[1].Content, original) {
								t.Fatal("revision did not replace retry or leaked the rejected claim")
							}
							props := m.reviews[1].Tools[0].Parameters["properties"].(map[string]any)
							if _, ok := props["revision"]; ok {
								t.Fatal("recursive revision offered")
							}
						}
						return
					}
				}
			}
		})
	}
}

func TestReadbackSeparatesAppSwitchFromViewLoss(t *testing.T) {
	for _, tc := range []struct {
		app     string
		changed bool
	}{
		{"first.private", false}, {"", false}, {"second.private", true},
	} {
		turn := []llm.Message{{Role: "user", Content: "Switch apps."}}
		for i, pair := range [][2]string{
			{`{"op":"observe"}`, `{"status":"observed","app":"first.private","items":[{"label":"private"}]}`},
			{`{"op":"key","key":"next_app"}`, switched},
			{`{"op":"observe"}`, `{"status":"observed","app":"` + tc.app + `","items":[{"label":"private"}]}`},
		} {
			id := strconv.Itoa(i)
			turn = append(turn, llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: id, Name: "computer_step", Arguments: pair[0]}}}, llm.Message{Role: "tool", ToolCallID: id, Content: pair[1]})
		}
		facts := readbackFacts(llm.Request{Messages: turn}, "The window changed.")
		raw, _ := json.Marshal(facts)
		if !facts.Input || facts.AppChanged != tc.changed || strings.Contains(string(raw), "private") {
			t.Fatal(tc, string(raw))
		}
	}
}

func TestDesktopMemorySeparatesDispatchFromUncertainDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, receipt, status, outcome string
	}{
		{"dispatched view lost", switched, "input_delivered", "delivered_view_lost"},
		{"lost binding before dispatch confirmed", `{"error":"window_changed_after_input: verify before continuing","failure":{"code":"window_changed_after_input","delivery":"unknown","recovery":"verify"}}`, "unknown", "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := session{provider: new(Provider)}
			r := &response{input: "private request"}
			s.active = r
			d := s.waitingDesktop()
			d.take(r)
			s.rememberDesktopStep(r, llm.ToolCall{ID: "key", Name: "computer_step", Arguments: `{"op":"key","key":"next_app"}`}, tc.receipt)
			s.rememberDesktopStep(r, llm.ToolCall{ID: "read", Name: "computer_step", Arguments: `{"op":"observe"}`}, `{"status":"observed","app":"private","items":[{"label":"private"}]}`)
			next := new(response)
			d.take(next)
			if next.evidence == nil || len(next.evidence.Attempts) != 1 || strings.Contains(next.evidence.passive().context(), "private") {
				t.Fatal("missing or private receipt")
			}
			a := next.evidence.Attempts[0]
			if a.Status != tc.status || len(a.Desktop) != 2 || a.Desktop[0].Key != "next_app" || a.Desktop[0].Outcome != tc.outcome || a.Desktop[1].Outcome != "observed" {
				t.Fatal("summary contradicts paired receipt", a)
			}
		})
	}
}

func TestReadbackRevisionProjectsOnlyRetainedQuotes(t *testing.T) {
	req := readbackRequest("tab", "")
	req.Messages[1].ToolCalls[0].Arguments = `{"op":"observe"}`
	req.Messages[2].Content = `{"status":"observed","items":[
		{"label":"Shelf","value":"K31","read_only":true},
		{"label":"Book code A19","value":"T32"},
		{"label":"Returns","empty":true}
	]}`
	facts := readbackFacts(req, "Shelf K31, code A19, T32, Returns.")
	for _, tc := range []struct {
		line     string
		mentions int
	}{
		{"A19.", 1},
		{"I can't verify the result.", 0},
	} {
		revise, _ := json.Marshal(map[string]string{"decision": "revise", "revision": tc.line})
		model := &scriptModel{verdicts: []string{string(revise), `{"decision":"release"}`}}
		s := session{provider: &Provider{model: model}}
		output, err := s.checkedReadback(t.Context(), facts, true)
		if err != nil || output != tc.line || len(model.reviews) != 2 {
			t.Fatal("missing independent verification", err)
		}
		var checked readbackEvidence
		if json.Unmarshal([]byte(model.reviews[1].Messages[1].Content), &checked) != nil || len(checked.Mentions) != tc.mentions {
			t.Fatal("removed quote left orphaned metadata", checked)
		}
		if tc.mentions > 0 {
			m := checked.Mentions[0]
			if m.Label != "" || m.Value != "" || m.Empty || m.ReadOnly || len(m.Parts) != 1 || m.Parts[0] != "A19" {
				t.Fatal("incorrect quote association", m)
			}
		}
		if len(facts.Mentions) != 3 || facts.Mentions[0].Label != "Shelf" || len(facts.Mentions[1].Parts) != 2 || !facts.Mentions[2].Empty {
			t.Fatal("verification mutated original evidence", facts)
		}
	}
}
