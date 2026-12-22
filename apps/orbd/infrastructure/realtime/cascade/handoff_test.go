package cascade

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestSelectorFailureRevokesControlWithoutClearingArtwork(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		cue  string
	}{
		{"confirmed", nil, "stopped computer control"},
		{"unconfirmed", errors.New("missing host receipt"), "Escape twice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var shared DesktopContinuation
			first := &response{nextInk: "art", drawing: &canvasPlan{Design: "stripe", Color: "green", brush: "pen", width: 4}, contours: `{"points":["100,150","200,300","150,210"]}`}
			shared.take(first)
			var origin session
			origin.recordCanvas(first, `{"status":"ink_ready","id":"art","finish":true,"seq":0}`)
			shared.confirmCanvas(first, origin.canvas)
			model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"mode":"unknown"}`}}}}
			p := NewCustom(model, &fakeEar{}, fakeSpeech{})
			defer p.Close()
			p.Continuation = &shared
			s, err := p.Open(t.Context(), realtime.Config{
				TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}},
				PauseDesktop: func(context.Context) (bool, error) { return tc.err == nil, tc.err },
			})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			// Any undecidable turn has the same safety behavior, independent of its words.
			if err := s.SendText("What is the capital of France?"); err != nil {
				t.Fatal(err)
			}
			if line := waitEvent(t, s, realtime.ResponseText).Text; !strings.Contains(line, tc.cue) {
				t.Fatal("wrong local revocation status")
			}
			waitEvent(t, s, realtime.ResponseDone)
			if len(model.requests()) != 1 || shared.canvas.mark != "art" || shared.canvas.Committed == nil {
				t.Fatal("revocation triggered a second inference or discarded committed artwork")
			}
		})
	}
}

func handoffSession(t *testing.T, model llm.Model, ear *fakeEar, shared *DesktopContinuation, typed bool) realtime.Session {
	t.Helper()
	p := NewCustom(model, ear, fakeSpeech{})
	p.Continuation = shared
	t.Cleanup(p.Close)
	s, err := p.Open(t.Context(), realtime.Config{
		TextOnly: typed, Language: "en",
		Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestHandoffDuringObservationKeepsVerifiedApplication(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"control","activate_app":"Safari"}`}},
		{{Done: true, Text: `{"mode":"revise_desktop","revision":"AtlasTwo"}`}},
	}}
	var shared DesktopContinuation
	ear := &fakeEar{}
	typed := handoffSession(t, model, ear, &shared, true)
	if err := typed.SendText("Find the map for AtlasOne in Safari."); err != nil {
		t.Fatal(err)
	}
	launch := waitEvent(t, typed, realtime.ToolCall)
	if !launch.ContinueApp || launch.RequestedApp != "Safari" {
		t.Fatal("expected a compound request")
	}
	if err := typed.RespondTool(launch.CallID, `{"status":"app_frontmost","app":"com.apple.Safari"}`); err != nil {
		t.Fatal(err)
	}
	read := waitEvent(t, typed, realtime.ToolCall)
	if read.Arguments != `{"op":"observe"}` {
		t.Fatal("missing initial observation")
	}
	typed.Close()
	voice := handoffSession(t, model, ear, &shared, false)
	ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Actually, I meant AtlasTwo."}
	next := waitEvent(t, voice, realtime.ToolCall)
	if next.ExpectedApp != "com.apple.Safari" || next.Arguments != `{"op":"observe"}` || next.RequestedApp != "" || next.CallID == read.CallID {
		t.Fatal("handoff did not start with a fresh observation of the verified app")
	}
	input := model.requests()[1].Messages[1].Content
	if !strings.Contains(input, "AtlasOne") || !strings.Contains(input, "com.apple.Safari") || strings.Contains(input, read.CallID) {
		t.Fatal("handoff must carry the original user goal and binding only")
	}
}

func TestHandoffRefreshesReturningSessionHistory(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"conversation"}`}}, {{Done: true, Text: "The first choice is red."}},
		{{Done: true, Text: `{"mode":"conversation"}`}}, {{Done: true, Text: "The second choice is blue."}},
		{{Done: true, Text: `{"mode":"conversation"}`}}, {{Done: true, Text: "Blue."}},
	}}
	var shared DesktopContinuation
	ear := &fakeEar{}
	typed := handoffSession(t, model, ear, &shared, true)
	voice := handoffSession(t, model, ear, &shared, false)
	if err := typed.SendText("Name a first color."); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, typed, realtime.ResponseDone)
	ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Name another color."}
	waitEvent(t, voice, realtime.ResponseDone)
	if err := typed.SendText("What was the second choice?"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, typed, realtime.ResponseDone)
	input := model.requests()[4].Messages[1].Content
	if strings.Count(input, "red.") != 1 || strings.Count(input, "blue.") != 1 || strings.Index(input, "red.") > strings.Index(input, "blue.") {
		t.Fatal("expected the two exchanges in order, without duplication")
	}
}

func TestInterruptedInputTransfersRestrictionsWithoutPermission(t *testing.T) {
	var shared DesktopContinuation
	r := &response{input: "Edit the field.", actionPending: true, pendingFingerprint: [32]byte{3}}
	shared.take(r)
	r.intent.task = desktopReference{
		Request: r.input, App: "private", surface: 57, Progress: "activated", Question: "really?",
		Restrictions: realtime.DesktopConstraints{KeyboardOnly: true}, Finish: "field", until: time.Now().Add(time.Minute),
	}
	shared.interrupt(r)
	_, first := shared.take(&response{})
	got := first.task
	if !got.Restrictions.KeyboardOnly || got.Request != r.input || got.Finish != "field" || got.App != "private" || got.surface != 57 || got.Progress != "delivery_unknown" || got.Question != "" || got.replay != r.pendingFingerprint {
		t.Fatal("pending input gained authority or lost a restriction")
	}
	shared.interrupt(r)
	if _, late := shared.take(&response{}); late.request != "" || late.task.valid() {
		t.Fatal("superseded response restored a consumed reference")
	}
}

// Leave the output channel buffered and unread. Closing at this instant
// must produce the same handoff as closing after the worker reads it.
func TestHandoffImmediatelyAfterDesktopReceipt(t *testing.T) {
	for _, tc := range []struct {
		op, result string
		bound      bool
	}{
		{"open_app", `{"status":"app_frontmost","app":"browser"}`, true},
		{"observe", `{"status":"observed","app":"browser"}`, true},
		{"prime", `{"status":"observed","app":"browser","items":[{"id":1}]}`, true},
		{"prime", `{"status":"observed","app":"browser"}`, false},
		{"observe", `{"status":"app_frontmost","app":"browser"}`, false},
		{"observe", `{"status":"observed","app":"browser","error":"unexpected_app"}`, false},
		{"observe", `{"status":"observed","app":"browser","recovery":"verify"}`, false},
	} {
		t.Run(tc.op, func(t *testing.T) {
			var shared DesktopContinuation
			r := &response{id: "origin", cancel: func() {}, input: "Find the map.", referenceID: "read", referenceOp: tc.op,
				outputs: map[string]chan string{"read": make(chan string, 1)}}
			r.intent.task = desktopReference{Request: r.input, until: time.Now().Add(time.Minute)}
			r.observed.Surface.Store(754)
			shared.take(r)
			s := &session{ctx: t.Context(), provider: &Provider{Continuation: &shared}, active: r}
			if err := s.RespondTool("wrong", tc.result); err == nil || r.intent.task.App != "" {
				t.Fatal("accepted a different operation's receipt")
			}
			if err := s.RespondTool("read", tc.result); err != nil {
				t.Fatal(err)
			}
			s.InterruptResponse(r.id)
			_, snapshot := shared.take(&response{})
			if (snapshot.task.App == "browser") != tc.bound || (snapshot.task.surface == 754) != tc.bound {
				t.Fatalf("unexpected handoff of %s", tc.result)
			}
		})
	}
}

// Exercise a question displaced by conversation and a read of another app.
// The former question cannot indirectly approve the browser edit. Only a
// new request with a fresh read can apply the corrected literal.
func TestSideTurnsPreserveMainDesktopTask(t *testing.T) {
	for _, tc := range []struct {
		name    string
		inspect bool
		stale   []string
	}{
		{"short agreement", false, []string{`{"mode":"continue_desktop"}`}},
		{"unbound control", true, []string{`{"mode":"control"}`, `{"mode":"conversation"}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			until := time.Now().Add(time.Minute)
			const browser = "org.example.browser"
			const surface = 86431
			interrupted := llm.ToolCall{Name: "computer_step", Arguments: `{"op":"replace","target":1,"text":"Sirius","old":"Vela"}`}
			initial := desktopReference{
				Request: "Fill in the Catalog search field without submitting it.", Update: "Use Vega instead.", Search: "Vega", Finish: "field",
				App: browser, surface: surface, Progress: "delivery_unknown", replay: desktopFingerprint(interrupted), Question: "Use Vega in the catalog?",
				Restrictions: realtime.DesktopConstraints{KeyboardOnly: true}, until: until,
			}
			shared := DesktopContinuation{task: initial, expires: until}
			m := &scriptModel{}
			add := func(text string) { m.script = append(m.script, []llm.Delta{{Done: true, Text: text}}) }
			add(`{"mode":"conversation"}`)
			add("Forty-two.")
			add(`{"decision":"release"}`)
			if tc.inspect {
				add(`{"mode":"inspect"}`)
				add("A calendar.")
			}
			for _, raw := range tc.stale {
				add(raw)
			}
			add("Okay.")
			add(`{"decision":"release"}`)
			if tc.inspect {
				add(`{"mode":"clarify_desktop","search_text":"Vega","finish":"field"}`)
				add(`{"mode":"resume_desktop","revision":"Return to the catalog","action_target":"catalog","search_text":"Vega","finish":"field"}`)
			} else {
				add(`{"mode":"revise_desktop","revision":"Return to the catalog","action_target":"catalog","finish":"field"}`)
			}
			m.script = append(m.script, []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: "new-edit", Name: "computer_step", Arguments: `{"op":"replace","target":9,"old":"Vela","text":"Vega"}`}}}})
			ear := &fakeEar{}
			typed := handoffSession(t, m, ear, &shared, true)
			voice := handoffSession(t, m, ear, &shared, false)
			checkPaused := func() {
				t.Helper()
				if got := shared.task; got != initial.park() || got.Question != "" || !got.Paused || got.until != until {
					t.Fatal("an intervening turn replaced the task, retained the question, or extended the deadline")
				}
			}
			if err := typed.SendText("What is seven times six?"); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, typed, realtime.ResponseDone)
			checkPaused()
			if tc.inspect {
				ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "What is in this window?"}
				side := waitEvent(t, voice, realtime.ToolCall)
				if side.Arguments != `{"op":"observe"}` || !side.Constraints.InspectionOnly || side.Constraints.KeyboardOnly || side.ExpectedApp != "" || side.ExpectedSurface != 0 {
					t.Fatal("side inspection inherited the main task's binding")
				}
				side.Observation.Surface.Store(111)
				if err := voice.RespondTool(side.CallID, `{"status":"observed","app":"calendar","items":[{"id":1,"label":"private-event"}]}`); err != nil {
					t.Fatal(err)
				}
				waitEvent(t, voice, realtime.ResponseDone)
				checkPaused()
			}
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: "Oui."}
			waitEvent(t, voice, realtime.ResponseDone)
			checkPaused()
			if err := typed.SendText("Return to the catalog and fill in the last corrected term without submitting."); err != nil {
				t.Fatal(err)
			}
			read := waitEvent(t, typed, realtime.ToolCall)
			if read.Arguments != `{"op":"observe"}` || read.ExpectedApp != browser || read.ExpectedSurface != surface || !read.Constraints.KeyboardOnly || read.Constraints.InspectionOnly || read.RequestedApp != "" {
				t.Fatal("resume skipped fresh verification or lost a restriction")
			}
			read.Observation.Surface.Store(surface)
			if err := typed.RespondTool(read.CallID, `{"status":"observed","app":"org.example.browser","items":[{"id":9,"role":"AXTextField","focused":true,"search_field":true,"value":"Vela"}]}`); err != nil {
				t.Fatal(err)
			}
			edit := waitEvent(t, typed, realtime.ToolCall)
			if edit.CallID != "new-edit" || edit.ExpectedApp != browser || edit.ExpectedSurface != surface || !edit.Constraints.KeyboardOnly || !strings.Contains(edit.Arguments, `"target":9`) {
				t.Fatal("missing corrected proposal with new target")
			}
			calls := m.requests()
			planner := calls[len(calls)-1].Messages
			if !strings.Contains(planner[0].Content, initial.Update) || !strings.Contains(planner[0].Content, initial.Request) {
				t.Fatal("return omitted the main goal or its latest correction")
			}
			for _, msg := range planner {
				if msg.Content == "Forty-two." || msg.Content == "A calendar." || msg.Content == "Oui." {
					t.Fatal("intervening exchange reached the resumed planner")
				}
			}
			selector := calls[len(calls)-2].Messages[1].Content
			if !strings.Contains(selector, `"paused":true`) || !strings.Contains(selector, `"search_text":"Vega"`) || strings.Contains(selector, "private-event") || strings.Contains(selector, "86431") || strings.Contains(selector, "Sirius") || strings.Contains(selector, `"question":`) {
				t.Fatal("side content, a private identifier, or the old question crossed the handoff")
			}
		})
	}
}

func TestSideTaskExpiryAndCancellation(t *testing.T) {
	for _, mode := range []string{"conversation", "feedback", "ink", "clear", "screen", "object", "text", "window", "work", "orb_page", "other", "inspect", "cancel_desktop"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			task := desktopReference{Request: "Look up the train.", Question: "Which train?", App: "browser", surface: 79, until: now.Add(time.Minute)}
			d := DesktopContinuation{task: task, expires: task.until}
			r := &response{}
			d.take(r)
			choice := turnContext{Mode: mode}
			if mode == "cancel_desktop" {
				var err error
				choice, err = decodeContext([]byte(`{"mode":"cancel_desktop"}`))
				if err != nil {
					t.Fatal(err)
				}
			}
			s := &session{}
			s.bindDesktop(r, choice, []llm.Message{{Role: "system"}, {Role: "user", Content: "The next turn."}})
			d.publish(r, nil, false)
			if mode == "cancel_desktop" {
				if d.task.valid() {
					t.Fatal("canceled task persisted")
				}
				return
			}
			if d.task != task.park() {
				t.Fatal("side turn lost a task or kept its question")
			}
			d.task.until = now.Add(-time.Second)
			next := &response{}
			d.take(next)
			if next.previousTask.valid() {
				t.Fatal("side turn renewed an expired task")
			}
		})
	}
}

func TestPausedTaskEvidenceIsBoundToTheRelationship(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		proposals  []string
		want       string
	}{
		{"independent key", "Press Tab.", []string{`{"mode":"control","new_action":"Press Tab","action_target":"Tab"}`}, "independent"},
		{"independent click", "Click the toolbar button.", []string{`{"mode":"control"}`, `{"mode":"control","new_action":"Click the toolbar button","action_target":"toolbar button"}`}, "independent"},
		{"old literal cannot start new work", "Press Tab.", []string{`{"mode":"control","search_text":"Vega"}`, `{"mode":"control","new_action":"Press Tab","action_target":"Tab"}`}, "independent"},
		{"old quote cannot launch", "I agree.", []string{`{"mode":"control","new_action":"Type Vega"}`}, "invalid"},
		{"explicit return", "Return to the catalog and fill it with the revised query.", []string{`{"mode":"resume_desktop","revision":"Return to the catalog","action_target":"catalog","finish":"field"}`}, "resume"},
		{"repeated literal", "Return to the catalog and fill it with the revised query.", []string{`{"mode":"resume_desktop","revision":"Return to the catalog","action_target":"catalog","search_text":"Vega","finish":"field"}`}, "resume"},
		{"question explicitly requested", "Ask me again about the catalog before editing.", []string{`{"mode":"clarify_desktop","revision":"Ask me again","search_text":"Vega","finish":"field"}`}, "ask"},
		{"repair cannot launch", "Return to the catalog and fill it.", []string{`{"mode":"clarify_desktop","search_text":"Vega"}`, `{"mode":"control","new_action":"fill it"}`}, "invalid"},
		{"copied old label", "Return to the catalog task and type the revised query.", []string{`{"mode":"resume_desktop","revision":"type the revised query","action_target":"catalog field","finish":"field"}`, `{"target":"catalog task"}`}, "resume"},
		{"repair cannot change mode", "Yes.", []string{`{"mode":"resume_desktop","revision":"Yes."}`, `{"mode":"control","target":"Yes"}`}, "invalid"},
		{"repeated assent", "Oui, oui.", []string{`{"mode":"resume_desktop","revision":"Oui, oui.","action_target":"oui"}`, `{"target":"Oui, oui."}`}, "none"},
		{"assent quoted as action", "Yes.", []string{`{"mode":"resume_desktop","revision":"Yes."}`, `{"target":"Yes"}`}, "none"},
		{"history as target", "Agreed.", []string{`{"mode":"revise_desktop","revision":"Agreed.","action_target":"catalog"}`, `{"target":"catalog"}`}, "none"},
		{"assent as new command", "Oui.", []string{`{"mode":"control","new_action":"Oui.","action_target":"Oui"}`, `{"target":""}`}, "none"},
		{"old question spent", "Sure.", []string{`{"mode":"continue_desktop"}`}, "none"},
		{"old target not current evidence", "Sure.", []string{`{"mode":"resume_desktop","revision":"Type Vega"}`, `{"mode":"conversation"}`}, "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{}
			for _, proposal := range tc.proposals {
				m.script = append(m.script, []llm.Delta{{Done: true, Text: proposal}})
			}
			s := session{provider: &Provider{model: m}}
			task := desktopReference{Request: "Type Vega", Search: "Vega", Finish: "field", Paused: true, App: "browser", surface: 7189, Restrictions: realtime.DesktopConstraints{KeyboardOnly: true}, until: time.Now().Add(time.Minute)}
			r := response{previousTask: task}
			messages := []llm.Message{{Role: "system"}, {Role: "user", Content: tc.text}}
			c, err := s.selectTurn(t.Context(), messages, &r)
			if (err != nil) != (tc.want == "invalid") || len(m.requests()) != len(tc.proposals) {
				t.Fatalf("unexpected selection %s: %v", c.Mode, err)
			}
			if err != nil {
				return
			}
			bound := s.bindDesktop(&r, c, messages)
			switch tc.want {
			case "independent":
				if bound.Mode != "control" || bound.boundApp != "" || bound.boundSurface != 0 || bound.Search != "" || bound.Finish != "" || !bound.Constraints.Empty() || r.following || r.parked.valid() {
					t.Fatal("independent request inherited an old target or lost control")
				}
			case "resume":
				if !r.following || bound.Mode != "control" || bound.boundApp != task.App || bound.boundSurface != task.surface || bound.Search != task.Search || bound.Finish != task.Finish || bound.Constraints != task.Restrictions {
					t.Fatal("explicit return lost the saved literal, target, or constraints")
				}
			case "ask":
				if bound.Mode != "conversation" || !r.question.valid() || r.question.Search != task.Search || r.following {
					t.Fatal("new question should preserve the literal without acting")
				}
			case "none":
				if bound.Mode != "conversation" || r.question.valid() || r.following {
					t.Fatal("revived an expired question")
				}
			}
		})
	}
}

func TestPausedTaskIndependentPlannerHistory(t *testing.T) {
	for _, tc := range []struct {
		name, text, proposal string
		keepHistory          bool
	}{
		{"new action", "Press Tab.", `{"mode":"control","new_action":"Press Tab","action_target":"Tab"}`, false},
		{"dependent action", "Look up Mercury for that project.", `{"mode":"control","search_text":"Mercury"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			until := time.Now().Add(time.Minute)
			const side = "That project is about planetary orbits."
			shared := DesktopContinuation{
				task:    desktopReference{Request: "Fill in the catalog.", App: "browser", surface: 54, Search: "Vega", Paused: true, until: until},
				recent:  []llm.Message{{Role: "user", Content: "What is the second project about?"}, {Role: "assistant", Content: side}},
				expires: until,
			}
			m := &scriptModel{script: [][]llm.Delta{
				{{Done: true, Text: tc.proposal}},
				{{Done: true, Text: "Ready."}},
			}}
			s := handoffSession(t, m, &fakeEar{}, &shared, true)
			if err := s.SendText(tc.text); err != nil {
				t.Fatal(err)
			}
			read := waitEvent(t, s, realtime.ToolCall)
			if read.ExpectedApp != "" || read.ExpectedSurface != 0 || read.Arguments != `{"op":"observe"}` {
				t.Fatal("expected independent read")
			}
			if err := s.RespondTool(read.CallID, `{"status":"observed","app":"editor","items":[{"id":1,"label":"toolbar"}]}`); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, s, realtime.ResponseDone)
			req := m.requests()
			if !strings.Contains(req[0].Messages[1].Content, side) {
				t.Fatal("side context missing from selector")
			}
			var found bool
			for _, msg := range req[1].Messages {
				found = found || msg.Content == side
				if strings.Contains(msg.Content, "Vega") {
					t.Fatal("planner inherited unrelated search term")
				}
			}
			if found != tc.keepHistory {
				t.Fatal("independent planner leaked a side exchange or lost required context")
			}
		})
	}
}

func TestExpiredQuestionIsReferenceOnlyForSideReply(t *testing.T) {
	until := time.Now().Add(time.Minute)
	const old = "Replace the term and submit?"
	shared := DesktopContinuation{
		task:    desktopReference{Request: "Fill the form.", App: "browser", Search: "Vega", Finish: "field", Paused: true, until: until},
		recent:  []llm.Message{{Role: "user", Content: "Ask before submitting."}, {Role: "assistant", Content: old}, {Role: "user", Content: "What is the product?"}, {Role: "assistant", Content: "117"}},
		expires: until,
	}
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"conversation"}`}},
		{{Done: true, Text: `{"name":"computer_step","arguments":{"op":"observe"}}`}},
		{{Done: true, Text: "Understood."}},
		{{Done: true, Text: `{"decision":"release"}`}},
	}}
	s := handoffSession(t, m, &fakeEar{}, &shared, true)
	if err := s.SendText("Yes."); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, s, realtime.ResponseText); got.Text != "Understood." || got.AwaitingClarification {
		t.Fatal("released obsolete call")
	}
	waitEvent(t, s, realtime.ResponseDone)
	got := m.requests()
	if len(got) != 4 || len(got[3].Tools) != 1 || got[3].Tools[0].Name != "review_draft" {
		t.Fatal("expected a single tool-free retry followed by draft review")
	}
	req := got[1]
	if len(req.Tools) != 0 || len(req.Messages) != 2 || req.Messages[1].Role != "user" || !strings.Contains(req.Messages[1].Content, old) || !strings.Contains(req.Messages[1].Content, "117") || !strings.Contains(req.Messages[1].Content, `"current_request":"Yes."`) {
		t.Fatal("a past question was offered as a new turn or side context was lost")
	}
	if retry := got[2]; len(retry.Tools) != 0 || len(retry.Messages) != 2 || retry.Messages[1].Content != "Yes." {
		t.Fatal("retry retained old instructions")
	}
	if !shared.task.Paused || shared.task.Search != "Vega" || shared.recent[len(shared.recent)-2].Content != "Yes." {
		t.Fatal("side reply rewrote the task or the original transcript")
	}
}
