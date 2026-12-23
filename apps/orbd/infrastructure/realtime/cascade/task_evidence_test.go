package cascade

import (
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestFailureFollowUpAcrossTurns(t *testing.T) {
	for _, tc := range []struct {
		name, patch, issue string
	}{
		{"noop", `{"id":4,"cell":"b2"}`, noChange},
		{"occupied", `{"id":4,"blocked_cell":"c1"}`, targetOccupied},
		{"ambiguous", `{}`, noTarget},
		{"veto", `{"id":4,"cell":"b1"}`, wrongDirection},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(name, args string) []llm.Delta {
				return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: name, ID: "proposal", Arguments: args}}}}
			}
			choose := func(body string) []llm.Delta { return call("select_context", `{"mode":"ink","drawing":{`+body+`}}`) }
			edit := choose(`"edit":"edit_object","layer":2`)
			model := &scriptModel{script: [][]llm.Delta{
				choose(`"edit":"add_separate","color":"multicolor"`), call(realtime.AnnotateScreen, placementBase),
				choose(`"edit":"add_detail","layer":1,"symbol_count":4`), call(realtime.AnnotateScreen, iconLayout),
				edit, call("edit_object", `{"id":4,"cell":"b2"}`),
				edit, call("edit_object", `{"id":2,"cell":"c1"}`),
				edit, call("edit_object", tc.patch),
			}}
			text := func(content string) []llm.Delta { return []llm.Delta{{Done: true, Text: content}} }
			release := text(`{"decision":"release"}`)
			explanation := editIssueDetail(tc.issue)
			if tc.issue == wrongDirection {
				model.objectVerdicts = []string{`{"authority":"unconditional","decision":"accept"}`, `{"reference":"independent","authority":"unconditional","decision":"accept"}`, `{"authority":"unconditional","reference":"independent","decision":"wrong_distance"}`, `{"authority":"unconditional","reference":"independent","decision":"wrong_direction"}`}
				model.script = append(model.script, call("edit_object", `{"id":4,"cell":"c2"}`))
			} else if tc.issue != targetOccupied && tc.issue != noTarget {
				model.script = append(model.script, call("edit_object", tc.patch))
			}
			model.script = append(model.script, text("The drawing did not change."), release,
				call("select_context", `{"mode":"conversation"}`), text("I moved it."), text(`{"decision":"withhold"}`),
				text(explanation), release, edit, call("edit_object", `{"id":4,"cell":"b1"}`))
			p := NewCustom(model, new(fakeEar), fakeSpeech{})
			defer p.Close()
			ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			send := func(q string) {
				t.Helper()
				if err := ss.SendText(q); err != nil {
					t.Fatal(err)
				}
			}
			move := func(q string) realtime.Event {
				t.Helper()
				send(q)
				ev := waitEvent(t, ss, realtime.ToolCall)
				if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
					t.Fatal(err)
				}
				waitEvent(t, ss, realtime.ResponseDone)
				return ev
			}
			move("Draw a board.")
			move("Add symbols.")
			move("Slide the umbrella up.")
			move("Slide the heart down.")
			const failed = "Take the umbrella's first turn again."
			send(failed)
			waitEvent(t, ss, realtime.ResponseDone)
			state, last := ss.(*session).canvasFacts()
			if last == nil || last.Status != "failed" || state.Committed.objects.Objects[3].Cell != "b2" || state.Pending != nil {
				t.Fatal("failure mutated the scene or left a pending command", last)
			}
			count := len(model.requests())
			send("Why?")
			got := waitEvent(t, ss, realtime.ResponseText)
			waitEvent(t, ss, realtime.ResponseDone)
			if got.Text != explanation {
				t.Fatalf("unexpected answer %q", got.Text)
			}
			reqs := model.requests()[count:]
			if len(reqs) != 5 {
				t.Fatalf("expected selection, two drafts and two reviews, got %d", len(reqs))
			}
			for i, req := range reqs {
				body := ""
				for _, m := range req.Messages {
					body += m.Content
				}
				if !strings.Contains(body, failed) || strings.Contains(body, tc.issue) != (i == 0) || !strings.Contains(body, explanation) ||
					state.mark != "" && strings.Contains(body, state.mark) {
					t.Errorf("request %d missing bounded task evidence or leaked a layer key", i)
				}
				if tc.issue == wrongDirection && (!strings.Contains(body, `"proposed_from":"b2"`) || !strings.Contains(body, `"proposed_to":"c2"`) || !strings.Contains(body, editIssueDetail(wrongDistance))) {
					t.Errorf("call %d lost the measured veto or reported a stale candidate", i)
				}
				if i == 3 && (len(req.Tools) != 0 || strings.Contains(body, "I moved it.")) {
					t.Error("retry gained a tool or retained the rejected answer")
				}
			}
			ev := move("Try again, this time slide it back down.")
			state, last = ss.(*session).canvasFacts()
			if !ev.TranslateInk || last.Status != "confirmed" || state.Committed.objects.Objects[3].Cell != "b1" || len(state.Recent) != 5 {
				t.Fatal("explicit retry did not produce one translation")
			}
		})
	}
}

func TestTaskHistoryLifetimeAndAuthority(t *testing.T) {
	d := new(DesktopContinuation)
	s := session{provider: &Provider{Continuation: d}}
	var first *taskEvidence
	for i := 0; i < 10; i++ {
		r := &response{input: "private request"}
		d.take(r)
		s.rememberAttempt(r, taskAttempt{Status: "failed", Request: "a bounded reference", Operation: "edit_object"})
		if first == nil {
			first = r.evidence
		}
	}
	if len(first.Attempts) != 1 || len(d.attempts) != 8 {
		t.Fatal("mutable snapshot or unbounded history")
	}
	old := new(response)
	d.take(old)
	old.input = "stale"
	d.attempts[0].at = time.Now().Add(-4 * time.Minute)
	current := new(response)
	d.take(current)
	if got := current.evidence; got == nil || len(got.Attempts) != 7 || got.Gap != 1 {
		t.Fatal("a side turn renewed or erased the attempt")
	}
	s.rememberAttempt(old, taskAttempt{Operation: "late"})
	if len(d.attempts) != 7 {
		t.Fatal("superseded writer published")
	}
	d.publish(current, nil, true)
	next := new(response)
	d.take(next)
	if next.evidence != nil {
		t.Fatal("stop must revoke historical context")
	}
}

func TestDesktopHistoryNeverPromotesUnverifiedInput(t *testing.T) {
	s := session{provider: new(Provider)}
	r := &response{input: "sensitive input"}
	s.active = r
	s.waitingDesktop().take(r)
	s.rememberDesktop(r, "input_delivered", "host secret", "verify")
	if got := r.evidence.Attempts[0]; got.Status != "unknown" || got.Cause != "verification_required" {
		t.Fatal(got)
	}
	s.rememberDesktop(r, "dangerous output", "host secret", "")
	if len(r.evidence.Attempts) != 1 || r.evidence.Attempts[0].Cause != "host_error" || strings.Contains(r.evidence.context(), "secret") {
		t.Fatal("unbounded desktop result")
	}
}

func TestRefusalWithoutDispatchSurvivesReviewAndRewrite(t *testing.T) {
	const refused = "Shift the missing label."
	const response = "No such label was present, so I left the diagram alone."
	text := func(raw string) []llm.Delta { return []llm.Delta{{Done: true, Text: raw}} }
	conversation := text(`{"mode":"conversation"}`)
	release := text(`{"decision":"release"}`)
	ss, m := openFeedbackGrid(t, conversation, text(response), release, conversation, text("The grid was added."), text(`{"decision":"withhold"}`), text("There was no matching label."), release)
	for _, q := range []string{refused, "How come?"} {
		if err := ss.SendText(q); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
	}
	rs := m.requests()
	if len(rs) != 9 {
		t.Fatalf("unexpected calls %d", len(rs))
	}
	for i, req := range rs[4:] {
		var body string
		for _, m := range req.Messages {
			body += m.Content
		}
		if !strings.Contains(body, "immediately_previous_non_action") || !strings.Contains(body, refused) || !strings.Contains(body, response) {
			t.Errorf("call %d dropped the preceding non-action", i)
		}
		if i == 3 && (len(req.Tools) != 0 || strings.Contains(body, "The grid was added.")) {
			t.Error("unsafe rewrite")
		}
	}
}

func TestServiceHistoryContainsOnlyReceiptStatus(t *testing.T) {
	s := session{provider: new(Provider)}
	r := &response{input: "private"}
	s.active = r
	s.waitingDesktop().take(r)
	for _, tt := range []struct{ op, raw, status string }{
		{"remember", `{"status":"updated","record":"private"}`, "updated"},
		{"saved_memory", `{"status":"not_found","query":"private"}`, "failed"},
		{"recall", `{"found":false}`, "failed"},
		{"recall", `{"found":true,"result":"private"}`, "found"},
		{"delegate", `{"accepted":true,"task_id":"private"}`, "accepted"},
		{"delegate", `{"accepted":true}`, "unknown"},
		{"post_note", `{"posted":true,"say":"private"}`, "posted"},
		{"post_note", `{"error":"private"}`, "failed"},
	} {
		s.rememberService(r, tt.op, []byte(tt.raw))
		if r.evidence.Attempts[0].Status != tt.status || strings.Contains(r.evidence.context(), "private") {
			t.Fatal(tt.op, r.evidence)
		}
	}
}

func TestSpokenReferencePreservesVerbatimEvidence(t *testing.T) {
	for _, spoken := range []bool{false, true} {
		const transcript = "Move the son up."
		const interpretation = "Move the sun up."
		m := &scriptModel{script: [][]llm.Delta{
			{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"design":"Move the sun up."}}`}},
			{{Done: true, Text: `{"id":4,"cell":"b2"}`}},
		}}
		ear := new(fakeEar)
		p := NewCustom(m, ear, fakeSpeech{})
		defer p.Close()
		ss, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
		if err != nil {
			t.Fatal(err)
		}
		defer ss.Close()
		s := ss.(*session)
		s.mu.Lock()
		s.recordCanvas(&response{nextInk: "private-grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("private-grid", 0))
		s.recordCanvas(&response{nextInk: "private-icons", contours: strings.ReplaceAll(iconLayout, "☂", "☀"), drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed}}, readyAck("private-icons", 0))
		s.mu.Unlock()
		ss.Events()
		if spoken {
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: transcript}
		} else if err := ss.SendText(transcript); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, ss, realtime.ToolCall)
		if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
		reqs := m.requests()
		if len(reqs) != 2 || len(m.objectChecks) != 1 || !ev.TranslateInk {
			t.Fatal("unexpected authority or dispatch")
		}
		for _, req := range []llm.Request{reqs[0], reqs[1], m.objectChecks[0]} {
			if !strings.Contains(req.Messages[1].Content, transcript) {
				t.Error("lost original wording")
			}
		}
		if strings.Contains(reqs[1].Messages[1].Content, `"automatic_transcript":true`) != spoken || strings.Contains(m.objectChecks[0].Messages[1].Content, interpretation) != spoken {
			t.Errorf("incorrect input source flag for spoken=%v", spoken)
		}
	}
}

func TestTravelRetryUsesEndpointsButReviewsFullMotion(t *testing.T) {
	const draft = "The red train vanished."
	const answer = "It moved from D3 to D5."
	model := &scriptModel{rejectReport: true, reportScript: [][]llm.Delta{{{Done: true, Text: draft}}}, script: [][]llm.Delta{{{Done: true, Text: answer}}}}
	s := session{provider: &Provider{model: model}}
	a := inkObject{ID: 1, Symbol: "★", Cell: "d3", Color: "blue"}
	b := a
	b.Cell = "d5"
	report := effectReport{Language: "en", Effect: drawingEffect{Action: "translate", Animated: true, Changes: []memberChange{describeChange(&a, &b)}}}
	_, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt, report, func(realtime.EventKind, string) { t.Fatal("released an unverified claim") }, func(string) error { t.Fatal("spoke an unverified claim"); return nil })
	if err != errUnsupportedReport || len(model.reportReviews) != 2 || len(model.requests()) != 1 {
		t.Fatal("caption bypassed verification", err)
	}
	retry := model.requests()[0]
	body := retry.Messages[1].Content
	if len(retry.Tools) != 0 || strings.Contains(body, draft) || strings.Contains(body, "★") || !strings.Contains(body, "d3") || !strings.Contains(body, "d5") {
		t.Fatal("wrong evidence in stripped-down retry")
	}
	if review := model.reportReviews[1].Messages[1].Content; !strings.Contains(review, "★") || !strings.Contains(review, answer) {
		t.Fatal("missing original facts in final verification")
	}
}

func TestInterruptionFeedbackKeepsTheLastNonAction(t *testing.T) {
	text := func(raw string) []llm.Delta { return []llm.Delta{{Done: true, Text: raw}} }
	const first = "Use the earlier layout only if the missing tray is available."
	const refusal = "I could not verify that tray, so nothing changed."
	release := text(`{"decision":"release"}`)
	ss, m := openFeedbackGrid(t, text(`{"mode":"conversation"}`), text(refusal), release, text(`{"mode":"interruption_feedback"}`), text("The tray was not verified."), release)
	for _, q := range []string{first, "What prevented it?"} {
		if err := ss.SendText(q); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
	}
	calls := m.requests()
	if len(calls) != 7 {
		t.Fatalf("missing follow-up or review (%d calls)", len(calls))
	}
	for _, req := range calls[5:] {
		var content string
		for _, msg := range req.Messages {
			content += msg.Content
		}
		if !strings.Contains(content, first) || !strings.Contains(content, refusal) || !strings.Contains(content, "immediately_previous_non_action") {
			t.Fatal("missing previous non-action")
		}
		for _, tool := range req.Tools {
			if tool.Name != "review_draft" {
				t.Fatal("passive explanation gained action authority")
			}
		}
	}
}
