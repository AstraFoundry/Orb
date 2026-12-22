package cascade

import (
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestDesktopReferenceIsSingleUseAcrossSessions(t *testing.T) {
	now := time.Now()
	task := desktopReference{Request: "Look up the timetables", App: "browser", Question: "Use the regional route?", until: now.Add(time.Minute)}
	d := DesktopContinuation{task: task, expires: task.until}
	var one, two, three response
	d.take(&one)
	d.take(&two)
	if one.previousTask != task || two.previousTask.valid() {
		t.Fatal("candidate was lost or consumed twice")
	}
	one.question = task
	d.publish(&one, []llm.Message{{Role: "assistant", Content: "Late answer"}}, false)
	d.take(&three)
	if three.previousTask.valid() {
		t.Fatal("a superseded generation republished a stale question")
	}
	d.task = task
	d.task.until = now.Add(-time.Second)
	var expired response
	d.take(&expired)
	if expired.previousTask.valid() {
		t.Fatal("accepted expired answer")
	}
	for _, bad := range []desktopReference{
		{Request: "missing binding", Question: "Continue?", until: task.until},
		{Request: "completed", App: "browser", until: task.until},
		{Request: "expired", App: "browser", Question: "Continue?", until: now.Add(-time.Second)},
		{Request: "bounded", App: "browser", Question: "Continue?", Update: strings.Repeat("x", 2000), until: task.until},
	} {
		r := response{previousTask: bad}
		c := (&session{}).bindDesktop(&r, turnContext{Mode: "continue_desktop"}, []llm.Message{{Role: "system"}, {Role: "user", Content: "Oui."}})
		if c.Mode != "conversation" || r.following {
			t.Fatal("accepted an unbound confirmation")
		}
	}
}

func TestDesktopRepairCannotWidenScope(t *testing.T) {
	for _, second := range []string{`{"mode":"work"}`, `{"mode":"screen","subject":"entire display"}`, `{"mode":"launch","activate_app":"Browser"}`, `{"mode":"control"}`, `{"mode":"continue_desktop"}`, `{"mode":"revise_desktop","revision":"different target"}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"control","activate_app":"Browser"}`}}, {{Done: true, Text: second}}}}
		s := session{provider: &Provider{model: m}}
		if _, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "Das stimmt."}}); err == nil || len(m.requests()) != 2 {
			t.Fatalf("unexpected repair %s", second)
		}
	}
}

func TestContinuedTaskRejectsLostWindowOrApproval(t *testing.T) {
	for _, receipt := range []string{`{"status":"observed","app":"other","items":[{"id":1}]}`, `{"status":"observed"}`, `{"error":"declined_or_expired"}`, `{"error":"manual_input"}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"continue_desktop"}`}}}}
		p := NewCustom(m, &fakeEar{}, fakeSpeech{})
		p.Continuation = &DesktopContinuation{task: desktopReference{Request: "Find the red book", App: "browser", Question: "Search the catalog?", until: time.Now().Add(time.Minute)}}
		t.Cleanup(p.Close)
		s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		if err := s.SendText("Exacto."); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, s, realtime.ToolCall)
		if ev.ExpectedApp != "browser" || ev.Arguments != `{"op":"observe"}` {
			t.Fatal("unbound read")
		}
		if err := s.RespondTool(ev.CallID, receipt); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, s, realtime.ResponseDone)
		if p.Continuation.task.valid() || len(m.requests()) != 1 {
			t.Fatalf("continued after %s", receipt)
		}
	}
}

func TestDesktopChoiceAfterObservation(t *testing.T) {
	const question = "Open the weekday or weekend timetable?"
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"control"}`}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "q", Name: "clarify_desktop", Arguments: "{}"}}}},
		{{Done: true, Text: question}},
		{{Done: true, Text: `{"mode":"continue_desktop"}`}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Open the timetable on this site."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, s, realtime.ToolCall)
	if ev.Arguments != `{"op":"observe"}` {
		t.Fatal("expected initial read")
	}
	if err := s.RespondTool(ev.CallID, `{"status":"observed","app":"browser","items":[{"id":1,"label":"Weekday"},{"id":2,"label":"Weekend"},{"id":3,"label":"unrelated-marker"}]}`); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); !got.AwaitingClarification || got.Text != question {
		t.Fatal("unbound question")
	}
	if !waitEvent(t, s, realtime.ResponseDone).AwaitingClarification {
		t.Fatal("lost question")
	}
	if err := s.SendText("Weekends, please."); err != nil {
		t.Fatal(err)
	}
	ev = waitEvent(t, s, realtime.ToolCall)
	if ev.ExpectedApp != "browser" || ev.Arguments != `{"op":"observe"}` {
		t.Fatal("expected a bound reobservation")
	}
	if err := s.RespondTool(ev.CallID, `{"error":"declined_or_expired"}`); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, s, realtime.ResponseDone)
	req := m.requests()
	if len(req) != 4 || len(req[2].Tools) != 0 || req[2].WindowPreview != nil || !strings.Contains(req[3].Messages[1].Content, question) || strings.Contains(req[3].Messages[1].Content, "unrelated-marker") {
		t.Fatal("unexpected question or selector scope")
	}
}

func TestRejectedBatchAfterEditKeepsOnlyVerifiedProgress(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"control"}`}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "edit", Name: "computer_step", Arguments: `{"op":"type","target":1,"text":"oak"}`}}}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "submit", Name: "computer_step", Arguments: `{"op":"key","key":"return"}`}, {ID: "finish", Name: "finish", Arguments: "{}"}}}},
		{{Done: true, Text: "The field contains oak."}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	p.Continuation = &DesktopContinuation{}
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Fill the field with oak."); err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{`{"status":"observed","app":"browser","items":[{"id":1}]}`, `{"status":"edit_verified","app":"browser","items":[{"id":1,"value":"oak"}]}`} {
		ev := waitEvent(t, s, realtime.ToolCall)
		if err := s.RespondTool(ev.CallID, out); err != nil {
			t.Fatal(err)
		}
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != "The field contains oak." || got.AwaitingClarification {
		t.Fatal("lost verified edit")
	}
	waitEvent(t, s, realtime.ResponseDone)
	req := m.requests()
	if len(req) != 4 || len(req[3].Tools) != 0 || req[3].WindowPreview != nil || p.Continuation.task.Progress != "edit_verified" {
		t.Fatal("unexpected dispatch or lost task")
	}
}

// Replay the speech recognition error and corrected project spelling
// locally. No real conversation is sent to a provider.
func TestRepositoryCorrectionKeepsSafari(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"control","activate_app":"Safari"}`}},
		{{Done: true, Text: `{"mode":"clarify_desktop","correction":true}`}},
		{{Done: true, Text: "我先确认一下：你要在 Safari 里打开的是 Open Claw 的仓库，对吗？"}},
		{{Done: true, Text: `{"mode":"continue_desktop"}`}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	send := func(text string) {
		t.Helper()
		if err := s.SendText(text); err != nil {
			t.Fatal(err)
		}
	}
	send("帮我打开Open Cloud仓库，在Safari上面。")
	launch := waitEvent(t, s, realtime.ToolCall)
	if !launch.ContinueApp || launch.RequestedApp != "Safari" {
		t.Fatal("destination treated as an application")
	}
	if err := s.RespondTool(launch.CallID, `{"status":"app_frontmost","app":"com.apple.Safari"}`); err != nil {
		t.Fatal(err)
	}
	read := waitEvent(t, s, realtime.ToolCall)
	if read.Arguments != `{"op":"observe"}` {
		t.Fatal("missing initial read")
	}
	send("不对，你打错的是CLAW。")
	if err := s.RespondTool(read.CallID, `{"status":"observed"}`); err == nil {
		t.Fatal("old receipt still accepted")
	}
	if ev := waitEvent(t, s, realtime.ResponseText); !ev.AwaitingClarification || !strings.Contains(ev.Text, "Open Claw") {
		t.Fatal("missing task-specific question")
	}
	waitEvent(t, s, realtime.ResponseDone)
	send("对的，对的。")
	fresh := waitEvent(t, s, realtime.ToolCall)
	if fresh.ExpectedApp != "com.apple.Safari" || fresh.RequestedApp != "" || fresh.Arguments != `{"op":"observe"}` {
		t.Fatal("confirmation lost Safari or replayed an input")
	}
}

func TestQueryRepairCannotReselectAction(t *testing.T) {
	for _, value := range []string{"不要画圈", "Vela"} {
		m := &scriptModel{script: [][]llm.Delta{
			{{Done: true, Text: `{"mode":"clarify_desktop","search_text":"Vela"}`}},
			{{Done: true, Text: `{"value":"` + value + `"}`}},
		}}
		s := session{provider: &Provider{model: m}}
		task := desktopReference{Request: "Find Vela", App: "browser", until: time.Now().Add(time.Minute)}
		msgs := []llm.Message{{Role: "user", Content: task.Request}, {Role: "user", Content: "改为「不要画圈」，先问我。"}}
		c, err := s.selectTurn(t.Context(), msgs, &response{previousTask: task})
		if value == "Vela" && err == nil || value != "Vela" && (err != nil || c.Mode != "clarify_desktop" || c.Search != value) {
			t.Fatal(c, err)
		}
		reqs := m.requests()
		if len(reqs) != 2 || len(reqs[1].Tools) != 1 || reqs[1].Tools[0].Name != "quote_query" || strings.Contains(reqs[1].Messages[1].Content, "Vela") {
			t.Fatal("repair received stale context or executable tools")
		}
	}
}

func TestDesktopFieldNeedsCurrentSubmissionRequest(t *testing.T) {
	for _, tc := range []struct {
		name, source, proposal, quote string
		submit, invalid               bool
	}{
		{"correction", "Switch to lunar tide", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"action":"unchanged","evidence":""}`, false, false},
		{"explicit prohibition", "Correct it to lunar tide. Do not type or submit until I confirm.", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"action":"hold","evidence":"Do not type or submit until I confirm"}`, false, false},
		{"quote alone", "Correct it to lunar tide. Do not type or submit.", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"value":"Do not type or submit"}`, false, true},
		{"deferred without question", "Run that search after confirmation", `{"mode":"revise_desktop","revision":"Run that search"}`, `{"action":"submit_after_confirmation","evidence":"Run that search after confirmation"}`, false, true},
		{"submit after confirmation", "Switch to lunar tide. After I confirm, press Enter.", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"action":"submit_after_confirmation","evidence":"After I confirm, press Enter"}`, true, false},
		{"double encoded evidence", "Run that search now", `{"mode":"revise_desktop","revision":"Run that search"}`, `{"action":"submit_now","evidence":"\"Run that search\""}`, true, false},
		{"double encoded query", "Switch to lunar tide", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"action":"submit_now","evidence":"\"lunar tide\""}`, false, true},
		{"submit current field", "Run that search now", `{"mode":"revise_desktop","revision":"Run that search"}`, `{"action":"submit_now","evidence":"Run that search"}`, true, false},
		{"unrelated quote", "Switch to lunar tide", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"action":"submit_now","evidence":"press Enter"}`, false, true},
		{"quoted query", "Switch to lunar tide", `{"mode":"clarify_desktop","search_text":"lunar tide"}`, `{"action":"submit_now","evidence":"lunar tide"}`, false, true},
		{"assent", "Yes", `{"mode":"continue_desktop","submit_request":"Yes"}`, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: tc.proposal}}, {{Done: true, Text: tc.quote}}}}
			s := session{provider: &Provider{model: m}}
			task := desktopReference{Request: "Fill solar tide without submitting", Search: "solar tide", Finish: "field", App: "browser", surface: 471123, Question: "Use this field?", Restrictions: realtime.DesktopConstraints{KeyboardOnly: true}, until: time.Now().Add(time.Minute)}
			r := response{previousTask: task}
			msgs := []llm.Message{{Role: "system"}, {Role: "user", Content: tc.source}}
			c, err := s.selectTurn(t.Context(), msgs, &r)
			if (err != nil) != tc.invalid {
				t.Fatal(c, err)
			}
			if tc.invalid {
				return
			}
			bound := s.bindDesktop(&r, c, msgs)
			if c.Mode == "clarify_desktop" {
				if !r.question.valid() || bound.Mode != "conversation" || r.question.Finish != "field" || r.question.park().Finish != "field" || r.question.PendingSubmission != tc.submit || r.question.park().PendingSubmission {
					t.Fatal("clarification must not act")
				}
				r.previousTask = r.question
				r.previousTask.Question = "Use this value?"
				msgs[1].Content = "Yes"
				bound = s.bindDesktop(&r, turnContext{Mode: "continue_desktop"}, msgs)
			}
			if bound.Mode != "control" || !bound.Constraints.KeyboardOnly || bound.boundSurface != task.surface || strings.Contains(msgs[0].Content, "471123") || bound.Search == "" || (bound.Finish == "") != tc.submit || bound.submit != tc.submit {
				t.Fatal(bound)
			}
		})
	}
}

func TestClarificationRecoversOmittedSearchTerm(t *testing.T) {
	for _, tc := range []struct{ source, value, want string }{
		{"Change the query to “Save the Children”. Ask me first.", "Save the Children", "Save the Children"},
		{"更正，是「不要画圈」。先跟我确认检索词。", "不要画圈", "不要画圈"},
		{"Before acting, ask me to confirm the existing term.", "", "Vela"},
	} {
		m := &scriptModel{script: [][]llm.Delta{
			{{Done: true, Text: `{"mode":"clarify_desktop"}`}},
			{{Done: true, Text: `{"value":"` + tc.value + `"}`}},
		}}
		s := session{provider: &Provider{model: m}}
		r := response{previousTask: desktopReference{App: "browser", Request: "Search for Vela", Search: "Vela", until: time.Now().Add(time.Minute)}}
		msgs := []llm.Message{{Role: "system"}, {Role: "user", Content: tc.source}}
		c, err := s.selectTurn(t.Context(), msgs, &r)
		if err != nil {
			t.Fatal(err)
		}
		selected := s.bindDesktop(&r, c, msgs)
		reqs := m.requests()
		if r.question.Search != tc.want || selected.Mode != "conversation" || len(reqs) != 2 || len(reqs[1].Tools) != 1 || reqs[1].Tools[0].Name != "quote_query" || strings.Contains(reqs[1].Messages[1].Content, "Vela") {
			t.Fatal("unresolved correction or stale history")
		}
	}
}

func TestPendingSubmissionCannotOverrideNewFieldRestriction(t *testing.T) {
	s := session{}
	d := desktopReference{Request: "Leave the term in the field", App: "browser", Finish: "field", PendingSubmission: true, Search: "polar", Question: "Submit this term?", until: time.Now().Add(time.Minute)}
	for _, tc := range []struct {
		source, mode, finish string
		task                 desktopReference
	}{
		{"Only fill it. Do not run the search.", "continue_desktop", "field", d},
		{"Change the spelling instead.", "revise_desktop", "", d},
		{"Return to the previous task.", "resume_desktop", "", d.park()},
	} {
		r := response{previousTask: tc.task}
		bound := s.bindDesktop(&r, turnContext{Mode: tc.mode, Finish: tc.finish}, []llm.Message{{Role: "system"}, {Role: "user", Content: tc.source}})
		if bound.Mode != "control" || bound.submit || bound.Finish != "field" || r.task.PendingSubmission {
			t.Fatal("unanswered submission followed a changed request")
		}
	}
}
