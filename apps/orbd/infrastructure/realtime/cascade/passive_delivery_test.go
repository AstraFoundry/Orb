package cascade

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// No live canvas exists after restart or on a purely conversational turn.
// A pair of vetoes must terminate both text and audio delivery, preserve
// what the user said and never turn a failure notice into a question.
func TestPassiveTurnTerminatesWithoutCanvas(t *testing.T) {
	text := func(s string) []llm.Delta { return []llm.Delta{{Done: true, Text: s}} }
	rejected := text(`{"decision":"withhold"}`)
	for _, tc := range []struct {
		name, request string
		restart       bool
	}{
		{"conversation after a saved fact", "For our conversation only, the visiting choir came by ferry.", false},
		{"explanation after restart", "Why was the last change blocked?", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{
				text(`{"mode":"conversation"}`), text("I have stored it."), rejected,
				text("I changed it again."), rejected,
			}}
			sink := speechLog{lines: make(chan string, 8)}
			p := NewCustom(model, new(fakeEar), sink)
			defer p.Close()
			history := &DesktopContinuation{generation: 1, attempts: []taskAttempt{{Operation: "remember", Status: "updated", Stage: "receipt", turn: 1, at: time.Now()}}}
			if tc.restart {
				history = &DesktopContinuation{outcome: movementCheckpoint{At: time.Now(), From: "a1", To: "b1"}}
			}
			p.Continuation = history
			conn, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SendText(tc.request); err != nil {
				t.Fatal(err)
			}
			var line string
			timeout := time.After(3 * time.Second)
			for {
				select {
				case <-timeout:
					t.Fatal("missing terminal reply")
				case ev, ok := <-conn.Events():
					if !ok || ev.Kind == realtime.ToolCall || ev.Kind == realtime.Error || ev.AwaitingClarification || ev.Interrupted {
						t.Fatalf("unsafe delivery %+v", ev)
					}
					if ev.Kind == realtime.ResponseText {
						line += ev.Text
					}
					if ev.Kind != realtime.ResponseDone {
						continue
					}
					if line == "" || strings.Contains(line, "drawing") || strings.Contains(line, "stored") || strings.Contains(line, "changed") || len(sink.lines) != 1 || <-sink.lines != line {
						t.Fatalf("unexpected fallback or speech %q", line)
					}
					history.mu.Lock()
					defer history.mu.Unlock()
					if len(history.recent) != 2 || history.recent[0].Content != tc.request || history.recent[1].Content != line || history.task.valid() {
						t.Fatal("failed turn lost or granted authority")
					}
					calls := model.requests()
					if len(calls) != 5 || len(calls[3].Tools) != 0 || len(calls[3].Messages) != 2 || !strings.Contains(calls[3].Messages[0].Content, dialogueFacts) || !strings.Contains(calls[4].Messages[0].Content, dialogueFacts) {
						t.Fatal("retry lost service boundaries or gained authority")
					}
					return
				}
			}
		})
	}
}

func TestRenderFactsGroundMethodAcrossReview(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Text: `{"decision":"release"}`, Done: true}}}}
	s := &session{provider: &Provider{model: model}}
	s.recordCanvas(&response{nextInk: "private-base", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("private-base", 0))
	s.recordCanvas(&response{nextInk: "private-symbols", contours: iconLayout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed, Design: "private-design"}}, readyAck("private-symbols", 0))
	msg := llm.Message{Role: "user", Content: "How was that made? Just describe it."}
	original := s.passiveContext()
	retry := s.passiveReplyRetry(msg)[0].Content
	ok, err := s.reviewDraft(t.Context(), msg.Content, "I placed four symbols on a grid.")
	if !ok || err != nil {
		t.Fatal(err)
	}
	reviewer := model.requests()[0]
	for _, body := range []string{original, retry, reviewer.Messages[1].Content} {
		if !strings.Contains(body, `"placed_unicode_symbols":4`) || !strings.Contains(body, `"columns":3`) || !strings.Contains(body, `"rows":2`) || strings.Contains(body, "private-") {
			t.Fatalf("missing construction evidence or private layer leak: %s", body)
		}
	}
	s.canvas.Uncertain = true
	if len(s.renderedLayers()) != 0 {
		t.Fatal("unacknowledged layer exposed")
	}
}

func TestInterruptionExplanationReviewsFinalConstraint(t *testing.T) {
	text := func(v string) []llm.Delta { return []llm.Delta{{Done: true, Text: v}} }
	const unsupported = "The route was definitely forbidden."
	const grounded = "I couldn't verify the revised destination, so the marker stayed put."
	m := &scriptModel{script: [][]llm.Delta{
		text(`{"mode":"interruption_feedback"}`), text(unsupported), text(`{"decision":"withhold"}`), text(grounded), text(`{"decision":"release"}`),
	}}
	p := NewCustom(m, new(fakeEar), fakeSpeech{})
	defer p.Close()
	a := taskAttempt{Operation: "edit_object", Stage: "planning", Status: "failed", Initial: editIssueDetail(wrongDistance), Cause: unverifiedChange, Detail: editIssueDetail(unverifiedChange), Replanned: true, turn: 1, at: time.Now()}
	p.Continuation = &DesktopContinuation{generation: 1, attempts: []taskAttempt{a}}
	conn, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SendText("Why did it stop?"); err != nil {
		t.Fatal(err)
	}
	if got := waitEvent(t, conn, realtime.ResponseText).Text; got != grounded {
		t.Fatal(got)
	}
	if waitEvent(t, conn, realtime.ResponseDone).Interrupted {
		t.Fatal("failed to finish")
	}
	calls := m.requests()
	if len(calls) != 5 {
		t.Fatal(len(calls))
	}
	for i, req := range calls[1:] {
		b, _ := json.Marshal(req.Messages)
		if !strings.Contains(string(b), a.Initial) || !strings.Contains(string(b), a.Detail) || !strings.Contains(req.Messages[0].Content, reviewAttribution) || i == 2 && strings.Contains(string(b), unsupported) {
			t.Fatalf("attempts conflated or unsupported material retained on call %d", i)
		}
		if i%2 == 0 && len(req.Tools) > 0 || i%2 == 1 && (!req.RequireTool || len(req.Tools) != 1 || req.Tools[0].Name != "review_draft") {
			t.Fatal("unguarded retry")
		}
	}
}

// Registry names may contain adjectives unrelated to the rendered paint.
// Leave the planner's catalog intact but keep every surface that can
// produce or review public speech on the same presentation projection.
func TestRoleAndPaintStaySeparateThroughoutNarration(t *testing.T) {
	const strokes = `{"strokes":[{"row":2,"color":"red","symbols":"★♟♙"}]}`
	m := &scriptModel{script: [][]llm.Delta{{{Text: `{"decision":"release"}`, Done: true}}}}
	s := &session{provider: &Provider{model: m}}
	s.recordCanvas(&response{nextInk: "base", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("base", 0))
	s.recordCanvas(&response{nextInk: "members", contours: strokes, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed}}, readyAck("members", 0))
	state := s.canvasSnapshot()
	if state.Committed.objects == nil || len(state.Committed.objects.Objects) != 3 {
		t.Fatal("invalid catalog")
	}
	objects := state.Committed.objects.Objects
	e := state.Recent[len(state.Recent)-1]
	members := describeMembers(state.Committed.objects)
	report := effectReport{Language: "en", Effect: e, Members: members, Retained: members}
	if _, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt, report, func(realtime.EventKind, string) {}, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(m.reports) != 1 || len(m.reportReviews) != 1 {
		t.Fatal("missing draft or independent review")
	}
	a, b := objects[0], objects[0]
	b.Cell = "a2"
	change := drawingEffect{Action: "translate", Animated: true, Retired: &a, Changes: []memberChange{describeChange(&a, &b)}}
	s.canvas.Recent = append(state.Recent, change)
	req := []llm.Message{{Role: "system"}, {Role: "user", Content: "What was added?"}}
	s.addCanvasContext(req)
	feedback := s.feedbackMessages([]llm.Message{{Role: "system"}, req[1]}, turnContext{Focus: "design"})
	if ok, err := s.reviewDraft(t.Context(), req[1].Content, "Three red symbols were added."); err != nil || !ok {
		t.Fatal(err)
	}
	for index, body := range []string{m.reports[0].Messages[1].Content, m.reportReviews[0].Messages[1].Content, req[0].Content, feedback[0].Content, s.passiveReplyRetry(req[1])[0].Content, m.requests()[0].Messages[1].Content} {
		for _, object := range objects {
			if object.Name == "" || strings.Contains(body, "unicode_name") || strings.Contains(body, object.Name) || !strings.Contains(body, object.Symbol) || !strings.Contains(body, `"paint":{"color":"red"}`) {
				t.Fatalf("role or paint conflated on path %d", index)
			}
		}
	}
	if a.Name == "" || b.Name == "" || state.Layers[1].Members[0].Name == "" || members[0].Name == "" || objects[1].Name == objects[2].Name {
		t.Fatal("planner's exact role evidence was changed")
	}
}

// A detailed old veto cannot replace the much shorter receipt of a later
// success. Only the model chooses which result the user is asking about.
func TestConfirmedRetryRetainsButDoesNotForegroundOldVeto(t *testing.T) {
	before, ok := newObjectCatalog(`{"strokes":[{"row":2,"symbols":"♥ ☂","color":"blue"}]}`, gridFromGeometry(placementBase))
	if !ok {
		t.Fatal("invalid test catalog")
	}
	after, _, ok := before.apply(objectDelta{ID: 1, Cell: "b1"})
	if !ok {
		t.Fatal("invalid test move")
	}
	const old = "The proposal to C1 was rejected because that spot was occupied."
	const current = "The heart moved from A1 to B1 because B1 was free."
	oldMove := `{"decision":"release","needs_endpoints":true,"origin":"a1","destination":"c1"}`
	yes := `{"decision":"release","needs_endpoints":true,"origin":"a1","destination":"b1"}`
	no := `{"decision":"release","needs_endpoints":false}`
	text := func(s string) []llm.Delta { return []llm.Delta{{Done: true, Text: s}} }
	model := &scriptModel{script: [][]llm.Delta{text(oldMove), text(yes), text(no)}}
	d := new(DesktopContinuation)
	s := &session{provider: &Provider{model: model, Continuation: d}}
	prior := &response{input: "Move it if vacant."}
	d.take(prior)
	s.rememberAttempt(prior, taskAttempt{Status: "failed", Stage: "planning", Operation: "edit_object", Cause: targetOccupied, Detail: editIssueDetail(targetOccupied), Rejected: &rejectedTravel{"a1", "c1", targetOccupied}})
	moved := &response{input: "Try the next one.", canvasCall: "private", drawing: &canvasPlan{Edit: "edit_object"}, previous: &canvasPlan{objects: before}, result: &drawingResult{Status: "confirmed"}, effect: drawingEffect{Action: "translate", Animated: true, Changes: memberChanges(before.Objects, after.Objects, nil)}}
	d.take(moved)
	s.rememberDrawing(moved)
	follow := &response{input: "What made that work?"}
	d.take(follow)
	s.active = follow
	for _, tc := range []struct {
		q, draft string
		want     bool
	}{
		{follow.input, old, false},
		{follow.input, current, true},
		{"Why did the earlier attempt fail?", old, true},
	} {
		if got, err := s.reviewDraft(t.Context(), tc.q, tc.draft); err != nil || got != tc.want {
			t.Fatalf("draft %q: got %t, err %v", tc.draft, got, err)
		}
	}
	retry := s.passiveReplyRetry(llm.Message{Role: "user", Content: follow.input})
	for _, body := range []string{s.passiveContext(), retry[0].Content, model.requests()[0].Messages[1].Content} {
		for _, fact := range []string{`"confirmed_origin":"a1"`, `"confirmed_destination":"b1"`, `"destination_was_vacant_in_this_layer":true`, `"proposed_to":"c1"`} {
			if !strings.Contains(body, fact) || strings.Contains(body, "private") {
				t.Fatalf("missing fact %s or exposed private handle", fact)
			}
		}
	}
	skipped := &response{input: "A separate question."}
	d.take(skipped)
	if skipped.evidence.lastMotion() != nil || strings.Contains(skipped.evidence.context(), "immediately_previous_confirmed_motion") {
		t.Fatal("unrelated question inherited the immediate focus")
	}
}
