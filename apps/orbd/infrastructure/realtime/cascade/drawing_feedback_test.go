package cascade

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestDrawingFeedbackAfterAside(t *testing.T) {
	const conversation = `{"mode":"conversation"}`
	const release = `{"decision":"release"}`
	const withhold = `{"decision":"withhold"}`
	const leaked = "I just changed the paint."
	text := func(raw string) []llm.Delta { return []llm.Delta{{Text: raw, Done: true}} }
	record := []llm.Delta{{Text: leaked}, {Text: "<tool_call>invalid</tool_call>", Done: true}}
	for _, tc := range []struct {
		name    string
		replies [][]llm.Delta
	}{
		{"withheld", [][]llm.Delta{text(leaked), text(withhold), text(leaked), text(withhold)}},
		{"empty", [][]llm.Delta{text(""), text(" ")}},
		{"private", [][]llm.Delta{record, record}},
		{"selector payload", [][]llm.Delta{text(`{"drawing":{"edit":"replace_latest"},"mode":"ink"}`), text(`{"drawing":{},"mode":"ink"}`)}},
		{"invalid verdict", [][]llm.Delta{text(leaked), text("{}")}},
		{"unavailable", [][]llm.Delta{{{Err: errors.New("fixture failure")}}}},
		{"truncated", [][]llm.Delta{{{Text: leaked}}}},
		{"late fragment", [][]llm.Delta{{{Text: leaked}, {ArgumentFragment: &llm.ToolCall{ID: "unexpected"}, Done: true}}}},
		{"late tool", [][]llm.Delta{{{Text: leaked}, {ToolCalls: []llm.ToolCall{{ID: "unexpected", Name: realtime.AnnotateScreen, Arguments: `{"op":"clear"}`}}, Done: true}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := [][]llm.Delta{
				text(`{"mode":"ink","drawing":{"edit":"add_separate","brush":"grid","grid":{"rows":3,"columns":5,"first":"gray","alternate":"blue"},"caption":"Grid."}}`),
				text(conversation), text("Nine."), text(release),
				text(conversation),
			}
			m := &scriptModel{script: append(script, tc.replies...)}
			log := speechLog{lines: make(chan string, 16)}
			p := NewCustom(m, &fakeEar{}, log)
			defer p.Close()
			ss, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			var initial *canvasPlan
			for i, request := range []string{"Draw an alternating grid.", "Six plus three?", "Make the darker cells brown."} {
				if err := ss.SendText(request); err != nil {
					t.Fatal(err)
				}
				var caption, spoken strings.Builder
				calls := 0
			turn:
				for {
					select {
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					case ev, ok := <-ss.Events():
						if !ok || ev.Kind == realtime.Error || ev.Interrupted {
							t.Fatalf("turn %d stopped: %+v", i, ev)
						}
						switch ev.Kind {
						case realtime.ToolCall:
							calls++
							if i != 0 || calls != 1 || ev.Tool != realtime.AnnotateScreen {
								t.Fatal("unexpected action")
							}
							if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
								t.Fatal(err)
							}
						case realtime.ResponseText:
							caption.WriteString(ev.Text)
						case realtime.ResponseDone:
							break turn
						}
					}
				}
				for len(log.lines) > 0 {
					spoken.WriteString(<-log.lines)
				}
				line := caption.String()
				if line == "" || line != spoken.String() || strings.Contains(line, leaked) || strings.Contains(line, "tool_call") || strings.Contains(line, "fixture failure") {
					t.Fatalf("turn %d caption=%q speech=%q", i, line, spoken.String())
				}
				state := ss.(*session).canvasSnapshot()
				if state == nil || state.Committed == nil || len(state.Layers) != 1 || state.Pending != nil {
					t.Fatal("lost drawing")
				}
				if i == 0 {
					initial = state.Committed
				}
				if state.Committed != initial || i == 1 && line != "Nine." || i == 2 && !strings.Contains(line, "no drawing changes") {
					t.Fatalf("turn %d: unexpected result %q", i, line)
				}
			}
			if len(m.requests()) != len(script)+len(tc.replies) {
				t.Fatalf("unexpected retries: %d", len(m.requests()))
			}
		})
	}
}

func TestDeclinedDrawingUsesOnlySafeFeedback(t *testing.T) {
	const safe = "I didn't change it. Which stripe did you mean?"
	for _, tc := range []struct {
		name     string
		script   [][]llm.Delta
		released bool
	}{
		{"clarification", [][]llm.Delta{{{Text: safe, Done: true}}, {{Text: `{"decision":"release"}`, Done: true}}}, true},
		{"false claim", [][]llm.Delta{{{Text: "Success!", Done: true}}, {{Text: `{"decision":"withhold"}`, Done: true}}}, false},
		{"private record", [][]llm.Delta{{{Text: `{"mode":"ink","drawing":{}}`, Done: true}}}, false},
		{"fragment", [][]llm.Delta{{{Text: "Success!"}, {ArgumentFragment: &llm.ToolCall{ID: "late"}, Done: true}}}, false},
		{"tool", [][]llm.Delta{{{Text: "Success!"}, {ToolCalls: []llm.ToolCall{{Name: realtime.AnnotateScreen}}, Done: true}}}, false},
		{"truncated", [][]llm.Delta{{{Text: "Success!"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: tc.script}
			r := &response{result: &drawingResult{Operation: "ink", Status: "failed", Reason: "unresolved_edit"}}
			pending := &canvasPlan{Request: "private plan"}
			s := &session{active: r, provider: &Provider{model: m}, cfg: realtime.Config{Language: "en"}, canvas: canvasState{Pending: pending}}
			req := llm.Message{Role: "user", Content: "Change that stripe."}
			var caption, spoken strings.Builder
			complete, err := s.drawingDeclined(t.Context(), r, req, func(_ realtime.EventKind, line string) { caption.WriteString(line) }, func(line string) error { spoken.WriteString(line); return nil })
			if err != nil || len(complete) != 2 || complete[1].Content != spoken.String() || spoken.String() != caption.String() || s.canvas.Pending != pending || (spoken.String() == safe) != tc.released || !tc.released && !strings.Contains(spoken.String(), "couldn't apply") {
				t.Fatalf("speech %q, err %v", spoken.String(), err)
			}
			calls := m.requests()
			if len(calls) != len(tc.script) || len(calls[0].Tools) != 0 || calls[0].WindowPreview != nil || len(calls[0].Messages) != 2 || calls[0].Messages[1].Content != req.Content {
				t.Fatal("unsafe feedback context or extra calls")
			}
			if len(calls) > 1 && (len(calls[1].Tools) != 1 || calls[1].Tools[0].Name != "review_draft") {
				t.Fatal("feedback advertised executable tools")
			}
		})
	}
}

func TestDrawingFeedbackRespectsCancellationAndUnknownDelivery(t *testing.T) {
	m := new(scriptModel)
	s := &session{provider: &Provider{model: m}, canvas: canvasState{Committed: &canvasPlan{Design: "in memory"}}}
	req := llm.Message{Role: "user", Content: "change it"}
	block := func(realtime.EventKind, string) { t.Fatal("unexpected caption") }
	speak := func(string) error { t.Fatal("unexpected speech"); return nil }
	cause := errors.New("provider error")
	for _, r := range []*response{
		{mode: "ink", canvasCall: "sent", result: &drawingResult{Status: "unknown"}},
		{mode: "ink", drawing: &canvasPlan{}},
		{mode: "control"},
	} {
		if _, err := s.recoverDrawingFeedback(t.Context(), r, req, cause, block, speak); !errors.Is(err, cause) {
			t.Fatal("unexpected recovery", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.drawingDeclined(ctx, new(response), req, block, speak); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.recoverDrawingFeedback(ctx, &response{mode: "conversation"}, req, cause, block, speak); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(m.requests()) != 0 {
		t.Fatal("cancellation started another turn")
	}
}

func TestConfirmedDrawingBadCaptionNeverReplays(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_separate","brush":"pen","color":"green","design":"a green line"}}`}},
		{{Done: true, ToolCalls: []llm.ToolCall{{ID: "line", Name: realtime.AnnotateScreen, Arguments: `{"points":["100,100","200,200"]}`}}}},
	}, reportScript: [][]llm.Delta{
		{{Text: "Discard this first sentence. "}, {Done: true, ToolCalls: []llm.ToolCall{{Name: realtime.AnnotateScreen, Arguments: `{"op":"clear"}`}}}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	if err := ss.SendText("Draw one line."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ss, realtime.ToolCall)
	if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
		t.Fatal(err)
	}
	line := waitEvent(t, ss, realtime.ResponseText).Text
	if waitEvent(t, ss, realtime.ResponseDone).Interrupted || line != "The drawing changed, but I couldn't verify the details." {
		t.Fatal(line)
	}
	state, last := ss.(*session).canvasFacts()
	if len(m.requests()) != 2 || len(m.reports) != 1 || len(m.reportReviews) != 0 || state == nil || len(state.Layers) != 1 || state.Pending != nil || last == nil || last.Status != "confirmed" {
		t.Fatal("lost or replayed a confirmed edit")
	}
}

func openFeedbackGrid(t *testing.T, script ...[]llm.Delta) (*session, *scriptModel) {
	t.Helper()
	m := &scriptModel{script: append([][]llm.Delta{
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_separate","brush":"grid","grid":{"rows":3,"columns":5,"first":"gray","alternate":"blue"},"caption":"Grid."}}`}},
	}, script...)}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	t.Cleanup(func() { p.Close() })
	ss, err := p.Open(t.Context(), realtime.Config{Language: "zh-Hans", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	if err := ss.SendText("画个深浅交错的网格。"); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ss, realtime.ToolCall)
	if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	return ss.(*session), m
}

func TestDeclinedDrawingWithEmptyExplanation(t *testing.T) {
	// A rejected replacement must never leak the proposed caption, send
	// geometry or turn an empty answer into a generic response error.
	const proposal = `{"mode":"ink","drawing":{"edit":"recolor","layer":1,"color":"brown","caption":"Changed."}}`
	for _, tc := range []struct {
		reason    string
		selection string
		style     []llm.Delta
		pending   bool
	}{
		{"invalid_selection", `{"mode":"ink","drawing":{"edit":"replace_latest","brush":"grid","width":17,"grid":{"rows":3,"columns":5,"first":"brown","alternate":"white"},"caption":"Changed."}}`, nil, false},
		{"unavailable_edit", `{"mode":"ink","drawing":{"edit":"recolor","layer":2,"color":"brown","caption":"Changed."}}`, nil, false},
		{"unresolved_style", proposal, []llm.Delta{{Done: true, Text: `{"changes":[]}`}}, false},
		{"style_generation", proposal, []llm.Delta{{Err: errors.New("provider unavailable")}}, true},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			script := [][]llm.Delta{{{Text: tc.selection, Done: true}}}
			if tc.style != nil {
				script = append(script, tc.style)
			}
			script = append(script, []llm.Delta{{Done: true}})
			ss, m := openFeedbackGrid(t, script...)
			initial := ss.canvasSnapshot()
			if err := ss.SendText("那换成棕色系吧。"); err != nil {
				t.Fatal(err)
			}
			line := waitEvent(t, ss, realtime.ResponseText).Text
			if waitEvent(t, ss, realtime.ResponseDone).Interrupted || !strings.Contains(line, "原图没动") {
				t.Fatalf("unexpected reply %q", line)
			}
			state, last := ss.canvasFacts()
			if initial == nil || state == nil || state.Committed == nil || state.Committed != initial.Committed || (state.Pending != nil) != tc.pending || last == nil || last.Status != "failed" || last.Reason != tc.reason {
				t.Fatalf("unexpected drawing outcome %+v", last)
			}
			calls := m.requests()
			if tc.reason == "invalid_selection" {
				if len(calls) != 2 || !strings.Contains(line, "绘图方案") {
					t.Fatal("selector failure sampled or invented a diagnosis")
				}
				return
			}
			if len(calls) != 1+len(script) || len(calls[len(calls)-1].Tools) != 0 {
				t.Fatal("unexpected retries or tools")
			}
		})
	}
}

func TestDrawingFeedbackInterruptedDuringExplanation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	model := &blockingModel{started: make(chan struct{})}
	s := &session{provider: &Provider{model: model}}
	done := make(chan error, 1)
	go func() {
		_, err := s.drawingDeclined(ctx, new(response), llm.Message{Role: "user", Content: "Change the accent."}, func(realtime.EventKind, string) { t.Error("unexpected caption") }, func(string) error { t.Error("unexpected speech"); return nil })
		done <- err
	}()
	select {
	case <-model.started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("explanation never started")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("explanation ignored interruption")
	}
}

func TestDrawingFeedbackRetryIsIsolated(t *testing.T) {
	const request = "怎么不说话？"
	const answer = "抱歉，刚才没及时回应你。"
	ss, m := openFeedbackGrid(t,
		[]llm.Delta{{Done: true, Text: `{"mode":"conversation"}`}},
		[]llm.Delta{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"resume"}}`}},
		[]llm.Delta{{Done: true, Text: answer}},
		[]llm.Delta{{Done: true, Text: `{"decision":"release"}`}},
	)
	if err := ss.SendText(request); err != nil {
		t.Fatal(err)
	}
	if line := waitEvent(t, ss, realtime.ResponseText).Text; line != answer || waitEvent(t, ss, realtime.ResponseDone).Interrupted {
		t.Fatalf("unexpected response %q", line)
	}
	calls := m.requests()
	if len(calls) != 5 || len(calls[3].Tools) != 0 || calls[3].WindowPreview != nil || len(calls[3].Messages) != 2 || calls[3].Messages[1].Content != request || len(calls[4].Tools) != 1 || calls[4].Tools[0].Name != "review_draft" {
		t.Fatal("passive retry consumed unexpected authority or history")
	}
	prompt := calls[3].Messages[0].Content
	if !strings.Contains(prompt, "blue") || !strings.Contains(prompt, "gray") || strings.Contains(prompt, "深浅交错") || strings.Contains(prompt, "resume") || strings.Contains(prompt, "Grid.") {
		t.Fatalf("unexpected retry context %q", prompt)
	}
}

func TestLongDrawingNoticeSpeaksStageCaption(t *testing.T) {
	line := "First sentence. Second sentence. " + strings.Repeat("More detail. ", 18) + "End."
	want, note := realtime.StageCaption(line)
	var spoken, displayed string
	messages, err := drawingNotice(t.Context(), llm.Message{}, line, func(_ realtime.EventKind, s string) { displayed += s }, func(s string) error { spoken += s; return nil })
	if err != nil || note == "" || displayed != line || spoken != want || len(messages) != 2 || messages[1].Content != line {
		t.Fatal("speech and stage diverged", spoken, displayed, err)
	}
}

func TestConfirmedCaptionDeadlineUsesOnlyRewriteAllowance(t *testing.T) {
	for _, stage := range []string{"caption", "review", "exhausted"} {
		t.Run(stage, func(t *testing.T) {
			timeout := []llm.Delta{{Err: context.DeadlineExceeded}}
			draft := []llm.Delta{{Text: "The outline was added.", Done: true}}
			m := &scriptModel{}
			if stage == "review" {
				m.script = append(m.script, draft)
			}
			m.script = append(m.script, timeout)
			if stage == "exhausted" {
				m.script = append(m.script, timeout)
			} else {
				m.script = append(m.script, draft, []llm.Delta{{Text: `{"supported":true}`, Done: true}})
			}
			s := session{provider: &Provider{model: m}}
			var released int
			_, err := s.drawingCaption(t.Context(), llm.Message{Role: "user", Content: "Add an outline."}, "Report.", effectReport{Effect: drawingEffect{Action: "add"}}, func(k realtime.EventKind, text string) {
				if k == realtime.ResponseText {
					released++
				}
			}, func(string) error { return nil })
			if stage == "exhausted" {
				if err == nil || released != 0 || len(m.requests()) != 2 {
					t.Fatal(err, released)
				}
			} else if err != nil || released != 1 {
				t.Fatal(err, released)
			}
			for _, req := range m.requests() {
				if len(req.Tools) > 0 && (len(req.Tools) != 1 || req.Tools[0].Name != "verify_drawing_report") {
					t.Fatal("action after confirmed edit")
				}
			}
		})
	}
}

func TestDeclinedDrawingCanRewriteKnownConstraintWithoutDispatch(t *testing.T) {
	const answer = "The move from C1 to B1 did not run because B1 was occupied."
	m := &scriptModel{script: [][]llm.Delta{
		{{Text: "It moved.", Done: true}}, {{Text: `{"decision":"withhold"}`, Done: true}},
		{{Text: answer, Done: true}}, {{Text: `{"decision":"release"}`, Done: true}},
	}}
	r := &response{evidence: &taskEvidence{Attempts: []taskAttempt{{Stage: "planning", Status: "failed", Cause: targetOccupied, Rejected: &rejectedTravel{"c1", "b1", targetOccupied}}}}}
	s := &session{active: r, provider: &Provider{model: m}, cfg: realtime.Config{Language: "en"}}
	var spoken strings.Builder
	_, err := s.drawingDeclined(t.Context(), r, llm.Message{Role: "user", Content: "Use the empty one."}, func(realtime.EventKind, string) {}, func(line string) error { spoken.WriteString(line); return nil })
	if err != nil || spoken.String() != answer || len(m.requests()) != 4 {
		t.Fatal(err, spoken.String(), len(m.requests()))
	}
	for i, req := range m.requests() {
		if len(req.Tools) != i%2 || i%2 == 1 && req.Tools[0].Name != "review_draft" || req.WindowPreview != nil {
			t.Fatal(i)
		}
	}
}
