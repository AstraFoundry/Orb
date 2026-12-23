package cascade

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestContextProposalModes(t *testing.T) {
	for _, mode := range contextModes {
		c := turnContext{Mode: mode}
		switch mode {
		case "launch":
			c.ActivateApp = "Browser"
		case "object", "window", "text", "screen":
			c.Subject = "the tower"
		}
		raw, _ := json.Marshal(c)
		got, err := decodeContext(raw)
		if err != nil || !reflect.DeepEqual(got, c) {
			t.Fatalf("advertised mode %q failed to decode", mode)
		}
		if call, ok := got.firstCall(); ok && !got.allowsCall(call) {
			t.Fatal("inconsistent call", mode)
		}
	}
	for _, raw := range []string{
		`{"mode":"control","subject":"Field"}`, `{"mode":"screen","subject":"page","activate_app":"Browser"}`, `{"mode":"launch"}`,
		`{"mode":"ink","brush":"eraser"}`, `{"mode":"ink","color":"arbitrary"}`, `{"mode":"ink","width":17}`, `{"mode":"control","brush":"marker"}`,
		`{"mode":"unknown"}`, `{"mode":"object"}`, `{"mode":"window","subject":"\n"}`, `{"mode":"text","subject":null}`,
		`{"mode":"ink","subject":"window"}`, `{"mode":"feedback","mode":"clear"}`,
		`{"mode":"conversation","Mode":"work"}`, `{"mode":"ink","extra":true}`, `{"mode":"other"}{}`,
		`{"mode":"screen","subject":"` + strings.Repeat("a", 257) + `"}`,
	} {
		if _, err := decodeContext([]byte(raw)); err == nil {
			t.Error("accepted", raw)
		}
	}
}

func TestContextSelectorUsesDialogueOnly(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{{Name: "select_context", Arguments: `{"mode":"object","subject":"the tower","correction":true}`}}}}}}
	s := session{provider: &Provider{model: model}}
	latest := "你又读不到了？把它圈出来。"
	got, err := s.resolveContext(t.Context(), []llm.Message{
		{Role: "system", Content: "private page"},
		{Role: "user", Content: "the tower", Images: [][]byte{[]byte("private image")}},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "private operation", Arguments: "private argument"}}},
		{Role: "tool", Content: "private result"},
		{Role: "assistant", Content: "I see it."},
		{Role: "user", Content: latest},
	})
	if err != nil || got.Mode != "object" || got.Correction == nil || !*got.Correction {
		t.Fatal(got, err)
	}
	call, ok := got.firstCall()
	if !ok || call.Name != realtime.AnnotateScreen || got.allows("look_at_screen") || got.allows(realtime.ToolSpawnThinking) {
		t.Fatal(call)
	}
	req := model.requests()[0]
	if len(req.Tools) != 1 || req.Tools[0].Name != "select_context" || len(req.Messages) != 2 || req.WindowPreview != nil {
		t.Fatal("granted action authority")
	}
	in := req.Messages[1]
	if strings.Contains(in.Content, "private") || len(in.Images) != 0 || !strings.Contains(in.Content, "the tower") || !strings.Contains(in.Content, `"current_request":"`+latest+`"`) {
		t.Fatal(in)
	}
}

func TestContextRejectsUnsolicitedAuthority(t *testing.T) {
	pick := llm.ToolCall{Name: "select_context", Arguments: `{"mode":"object","subject":"a tower"}`}
	for _, calls := range [][]llm.ToolCall{{pick, pick}, {{Name: "computer_step", Arguments: `{"op":"click"}`}}} {
		m := &scriptModel{script: [][]llm.Delta{{{ToolCalls: calls, Done: true}}}}
		s := session{provider: &Provider{model: m}}
		if _, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "Which is it?"}}); err == nil {
			t.Fatal("accepted unsolicited calls")
		}
	}
	for _, mode := range []string{"feedback", "conversation"} {
		c := turnContext{Mode: mode}
		for _, name := range []string{"look_at_screen", realtime.AnnotateScreen, "computer_step", realtime.ToolSpawnThinking, realtime.ToolRespondPermission} {
			if c.allows(name) {
				t.Fatal(mode, name)
			}
		}
	}
	for _, mode := range []string{"guide", "inspect", "object", "text", "window", "ink", "clear", "work", "other"} {
		c := turnContext{Mode: mode}
		if c.allowsCall(llm.ToolCall{Name: "computer_step", Arguments: `{"op":"click"}`}) ||
			c.allowsCall(llm.ToolCall{Name: realtime.AnnotateScreen, Arguments: `{"op":"display_snapshot"}`}) {
			t.Fatal("scope escape", mode)
		}
	}
}

func TestOpenApplicationBeforeAnyWindowRead(t *testing.T) {
	for _, tc := range []struct{ request, name, receipt, want string }{
		{"打开系统设置。", "系统设置", `{"status":"app_frontmost"}`, "The app is in front."},
		{"打开Safari。", "Safari", `{"error":"declined_or_expired"}`, "That step wasn't approved, so I stopped."},
		{"Open Safari.", "Safari", `{"error":"off"}`, "Start computer control first."},
		{"Open Safari.", "Safari", `{"status":"app_frontmost","error":"interrupted"}`, "I couldn't confirm the app opened."},
		{"Open it.", "Safari", "", "Which target did you mean?"},
	} {
		t.Run(tc.request+tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{{Name: "select_context", Arguments: `{"mode":"launch","activate_app":"` + tc.name + `"}`}}}}}}
			wantRequests := 1
			if tc.receipt == "" {
				wantRequests = 3
				model.script = append(model.script, []llm.Delta{{Text: `{"mode":"conversation"}`, Done: true}}, []llm.Delta{{Text: tc.want, Done: true}})
			}
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err = s.SendText(tc.request); err != nil {
				t.Fatal(err)
			}
			if tc.receipt != "" {
				ev := waitEvent(t, s, realtime.ToolCall)
				if ev.Tool != "computer_step" || ev.Arguments != `{"op":"open_app"}` || ev.RequestedApp != tc.name {
					t.Fatal(ev)
				}
				if err = s.RespondTool(ev.CallID, tc.receipt); err != nil {
					t.Fatal(err)
				}
			}
			if got := waitEvent(t, s, realtime.ResponseText).Text; got != tc.want {
				t.Fatal(got)
			}
			waitEvent(t, s, realtime.ResponseDone)
			if len(model.requests()) != wantRequests {
				t.Fatal("unexpected follow-up")
			}
		})
	}
}

// A hidden Orb dashboard and stale conversation can disagree with the
// current desktop. Inspect what the model actually gets, not just its reply.
func TestDesktopEvidenceExcludesOrbDashboard(t *testing.T) {
	for _, result := range []string{`"A green document on the Mac display."`, `{"error":"screen unavailable"}`} {
		model := &scriptModel{script: [][]llm.Delta{
			{{Text: `{"mode":"screen","subject":"What is on the Mac display now?"}`, Done: true}},
			{{Text: "Answer.", Done: true}},
		}}
		p := NewCustom(model, &fakeEar{}, fakeSpeech{})
		defer p.Close()
		p.SetPageLine(func() string { t.Error("read Orb dashboard during a screen turn"); return "red dashboard" })
		sess, err := p.Open(t.Context(), realtime.Config{TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{
			{Name: realtime.AnnotateScreen}, {Name: "look_at_screen"}, {Name: "look_at_page"}, {Name: "use_page"}, {Name: "computer_step"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		defer sess.Close()
		s := sess.(*session)
		s.history = []llm.Message{{Role: "user", Content: "Which Orb page?"}, {Role: "assistant", Content: "blue dashboard"}}
		if err := s.InjectContext("yesterday's orange dashboard"); err != nil {
			t.Fatal(err)
		}
		if err := s.SendText("What is on my screen?"); err != nil {
			t.Fatal(err)
		}
		call := waitEvent(t, s, realtime.ToolCall)
		if call.Tool != "look_at_screen" {
			t.Fatal(call)
		}
		if err := s.RespondTool(call.CallID, result); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, s, realtime.ResponseDone)
		requests := model.requests()
		if len(requests) != 2 {
			t.Fatal(len(requests))
		}
		last := requests[1]
		for _, m := range last.Messages {
			if strings.Contains(m.Content, "dashboard") {
				t.Error("page data in visual answer", m.Role)
			}
		}
		if len(last.Tools) != 0 || last.Messages[len(last.Messages)-1].Content != result {
			t.Error("lost screen result")
		}
	}
}

func TestOrbDashboardIsItsOwnSource(t *testing.T) {
	for _, mode := range contextModes {
		c := turnContext{Mode: mode}
		if c.allows("look_at_page") != (mode == "orb_page") || c.allows("use_page") != (mode == "orb_page") {
			t.Fatal(mode)
		}
	}
	m := &scriptModel{script: [][]llm.Delta{{{Text: `{"mode":"orb_page"}`, Done: true}}, {{Text: "On the Goals page.", Done: true}}}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	p.SetPageLine(func() string { return "internal route 937" })
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, PrimeDesktop: true, Tools: []realtime.Tool{{Name: "look_at_page"}, {Name: "use_page"}, {Name: "computer_step"}, {Name: "look_at_screen"}, {Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Which page is selected inside Orb?"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, s, realtime.ResponseDone)
	calls := m.requests()
	if len(calls) != 2 || !strings.Contains(calls[1].Messages[0].Content, "internal route 937") || len(calls[1].Tools) != 2 {
		t.Fatal("lost Orb context")
	}
	for _, tool := range calls[1].Tools {
		if !pageTool(tool.Name) {
			t.Fatal(tool.Name)
		}
	}
}

func TestLaunchFollowupStopsForSpecificHostDecision(t *testing.T) {
	for _, tc := range []struct{ reason, want string }{
		{"manual_input", "I detected manual input and stopped."},
		{"unexpected_app", "A different app is in front, so I stopped."},
		{"window_not_ready", "I couldn't verify the target window, so I stopped."},
		{"view_changed", "The display or sharing settings changed. I need a fresh view of the window."},
		{"user_takeover_or_screen_changed", "I couldn’t verify the original target. I haven’t sent any further input."},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"control","activate_app":"Safari"}`}}}}
			p := NewCustom(m, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("Open Safari and click Bookmarks."); err != nil {
				t.Fatal(err)
			}
			for _, step := range []struct{ args, receipt string }{
				{`{"op":"open_app"}`, `{"status":"app_frontmost","app":"com.apple.Safari"}`},
				{`{"op":"observe"}`, `{"error":"` + tc.reason + `: stop"}`},
			} {
				ev := waitEvent(t, s, realtime.ToolCall)
				if ev.Arguments != step.args {
					t.Fatal(ev)
				}
				if err := s.RespondTool(ev.CallID, step.receipt); err != nil {
					t.Fatal(err)
				}
			}
			if got := waitEvent(t, s, realtime.ResponseText).Text; got != tc.want {
				t.Fatal(got)
			}
			waitEvent(t, s, realtime.ResponseDone)
			if len(m.requests()) != 1 {
				t.Fatal("planner ran after a terminal desktop receipt")
			}
		})
	}
}

func TestPointAndExplainKeepsTheQuestion(t *testing.T) {
	const answer = "The address bar accepts either a URL or search terms."
	model := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"text","subject":"Address","explain":true}`}},
		{{Done: true, Text: answer}},
	}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Mark Address and explain what it does."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, s, realtime.ToolCall)
	if ev.Tool != realtime.AnnotateScreen || strings.Contains(ev.Arguments, "explain") {
		t.Fatal(ev)
	}
	if err := s.RespondTool(ev.CallID, `{"status":"highlighted","finish":true}`); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != answer {
		t.Fatal(got)
	}
	waitEvent(t, s, realtime.ResponseDone)
	reqs := model.requests()
	if snapshot := s.(*session).canvasSnapshot(); snapshot == nil || snapshot.LastPoint != "Address" {
		t.Fatal("lost the marked subject")
	}
	if len(reqs) != 2 || len(reqs[1].Tools) != 0 || reqs[1].WindowPreview != nil {
		t.Fatal("unexpected authority in explanation")
	}
}

func TestInspectionSubjectIsNotAnActionTarget(t *testing.T) {
	choice, err := decodeContext([]byte(`{"constraints":{"inspection_only":true},"mode":"inspect","subject":"the big rectangle in the center of the active window"}`))
	if err != nil || choice.Mode != "inspect" || !choice.Constraints.InspectionOnly || choice.Subject != "" {
		t.Fatal("incorrect inspection projection", err)
	}
	call, ok := choice.firstCall()
	if !ok || call.Name != "computer_step" || call.Arguments != `{"op":"observe"}` {
		t.Fatal("subject granted input or broader capture", call)
	}
}
