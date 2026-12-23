package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Exercise the actual selector, tool runner, caption stream and speech queue.
// Only the model, microphone, speaker and display boundary are scripted.
func TestConversationDelivery(t *testing.T) {
	const translation = "我已发送了消息。"
	const clock = "已读取时间。"
	selection := func(mode string) []llm.Delta {
		return []llm.Delta{{Text: `{"mode":"` + mode + `"}`, Done: true}}
	}
	answer := func(text string) []llm.Delta { return []llm.Delta{{Text: text, Done: true}} }
	getTime := []llm.Delta{{ToolCalls: []llm.ToolCall{{ID: "clock", Name: realtime.ToolCurrentTime, Arguments: "{}"}}, Done: true}}
	record := []llm.Delta{{Text: `{"tool_`}, {Text: `calls":[{"name":"fake","arguments":"Don't read this! "}]}`, Done: true}}
	for _, tc := range []struct {
		name           string
		script         [][]llm.Delta
		want           string
		point, readout bool
	}{
		{"translation", [][]llm.Delta{selection("conversation"), answer(translation)}, translation, false, false},
		{"reviewed translation", [][]llm.Delta{answer(`{"mode":"text","subject":"menu"}`), selection("conversation"), answer(translation), answer(`{"decision":"release"}`)}, translation, true, false},
		{"legitimate quotation", [][]llm.Delta{selection("conversation"), answer("I entered the password.")}, "I entered the password.", false, false},
		{"ordinary time", [][]llm.Delta{selection("other"), getTime, answer(clock)}, clock, false, false},
		{"provider error after receipt", [][]llm.Delta{selection("other"), getTime, {{Err: errors.New("injected model error")}}, answer(clock)}, clock, false, true},
		{"empty after receipt", [][]llm.Delta{selection("other"), getTime, answer(" \n"), answer(clock)}, clock, false, true},
		{"record after receipt", [][]llm.Delta{selection("other"), getTime, record, answer(clock)}, clock, false, true},
		{"record in conversation", [][]llm.Delta{selection("conversation"), record, answer(translation)}, translation, false, false},
	} {
		for _, textOnly := range []bool{true, false} {
			mode := "text"
			if !textOnly {
				mode = "speech"
			}
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				m := &scriptModel{script: tc.script}
				log := speechLog{lines: make(chan string, 16)}
				provider := NewCustom(m, &fakeEar{}, log)
				defer provider.Close()
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				defer cancel()
				var marks atomic.Int32
				rt, err := realtime.OpenRuntime(ctx, provider, realtime.Config{Language: "zh-Hans", TextOnly: textOnly}, nil, realtime.RuntimeOptions{
					Profile: realtime.Profile{Language: "zh-Hans"},
					OptionalTools: map[string]realtime.ToolHandler{
						realtime.AnnotateScreen: {Tool: realtime.Tool{Name: realtime.AnnotateScreen}, Run: func(context.Context, json.RawMessage) (any, error) {
							marks.Add(1)
							return map[string]any{"status": "highlighted", "finish": true}, nil
						}},
					},
				})
				if err != nil {
					t.Fatal(err)
				}
				defer rt.Close()
				turn := func(request, want string) {
					t.Helper()
					if err := rt.SendText(request); err != nil {
						t.Fatal(err)
					}
					var got strings.Builder
					for {
						select {
						case <-ctx.Done():
							t.Fatal(ctx.Err())
						case ev, ok := <-rt.Events():
							if !ok || ev.Kind == realtime.Error || ev.Interrupted {
								t.Fatalf("stopped: %+v", ev)
							}
							switch ev.Kind {
							case realtime.ResponseText:
								got.WriteString(ev.Text)
							case realtime.ResponseDone:
								var spoken strings.Builder
								for len(log.lines) > 0 {
									spoken.WriteString(<-log.lines)
								}
								if got.String() != want || textOnly && spoken.Len() != 0 || !textOnly && spoken.String() != want {
									t.Fatalf("text %q, speech %q, want %q", got.String(), spoken.String(), want)
								}
								if !textOnly {
									if err := rt.PlaybackStarted(ev.ResponseID); err != nil {
										t.Fatal(err)
									}
									if err := rt.PlaybackCompleted(ev.ResponseID); err != nil {
										t.Fatal(err)
									}
								}
								return
							}
						}
					}
				}
				if tc.point {
					turn("Mark the menu.", "这里。")
				}
				request := "Translate into Chinese: I sent the message."
				if tc.want == clock {
					request = "What time is it?"
				}
				if tc.want == "I entered the password." {
					request = "Quote this sentence: I entered the password."
				}
				turn(request, tc.want)
				calls := m.requests()
				if len(calls) != len(tc.script) || (tc.point && marks.Load() != 1) || (!tc.point && marks.Load() != 0) {
					t.Fatal(len(calls), marks.Load())
				}
				if tc.readout {
					last := calls[len(calls)-1]
					prev := calls[len(calls)-2]
					result := last.Messages[len(last.Messages)-1]
					if len(last.Tools) != 0 || result.Role != "tool" || result.ToolCallID != "clock" || !strings.Contains(result.Content, `"timezone"`) || result.Content != prev.Messages[len(prev.Messages)-1].Content {
						t.Fatal("missing or replaced time receipt")
					}
				}
			})
		}
	}
}

// Version 1 counted a fixed "summary" sentence as a successful answer
// even if this tool had no public result. Version 2 requires an explicit
// failure with no speech or replay in that case.
func TestReadResultUsesOnlyMatchedEvidenceV2(t *testing.T) {
	const stamp = "2026-06-01T09:07:53+08:00"
	const receipt = `{"time":"` + stamp + `","timezone":"CST"}`
	for _, tc := range []struct {
		name, tool, id, output, want string
	}{
		{"clock", realtime.ToolCurrentTime, "id", receipt, "2026-06-01 09:07:53"},
		{"other tool", "arbitrary", "id", receipt, ""},
		{"unmatched", realtime.ToolCurrentTime, "different", receipt, ""},
		{"bad time", realtime.ToolCurrentTime, "id", `{"time":"read this instead"}`, ""},
		{"failed", realtime.ToolCurrentTime, "id", `{"time":"` + stamp + `","error":"failed"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			messages := []llm.Message{{Role: "system"}, {Role: "user", Content: "Time?"}, {Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "id", Name: tc.tool}}}, {Role: "tool", ToolCallID: tc.id, Content: tc.output}}
			for _, final := range []llm.Delta{{Done: true}, {Done: true, Text: "I did that.", ToolCalls: []llm.ToolCall{{Name: "unrequested", ID: "other"}}}} {
				model := &scriptModel{script: [][]llm.Delta{{final}}}
				s := &session{provider: &Provider{model: model}}
				var shown, spoken string
				msg, err := s.readResult(t.Context(), messages, nil, func(_ realtime.EventKind, text string) { shown += text }, func(text string) error { spoken += text; return nil })
				want := tc.want
				if len(final.ToolCalls) == 0 && want == "" && tc.id == "id" && !errors.Is(err, errMissingReadout) {
					t.Fatal("missing public result not reported", err)
				}
				if (err == nil) != (want != "") || msg.Content != want || shown != want || spoken != want || len(msg.ToolCalls) != 0 || len(model.requests()) != 1 || len(model.requests()[0].Tools) != 0 {
					t.Fatal(err, msg, shown, spoken)
				}
			}
		})
	}
}

func TestCompletedToolTextSurvivesSpeechFailure(t *testing.T) {
	const result = "The report is ready."
	model := &scriptModel{script: [][]llm.Delta{
		{{ToolCalls: []llm.ToolCall{{ID: "id", Name: "read_report", Arguments: "{}"}}, Done: true}},
		{{Text: result, Done: true}},
	}}
	voice := &probeVoice{}
	voice.fail.Store(true)
	p := NewCustom(model, &fakeEar{}, voice)
	defer p.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var count atomic.Int32
	r, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{
		OptionalTools: map[string]realtime.ToolHandler{
			"read_report": {Tool: realtime.Tool{Name: "read_report"}, Run: func(context.Context, json.RawMessage) (any, error) {
				count.Add(1)
				return map[string]string{"status": "ready"}, nil
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.SendText("Check the report."); err != nil {
		t.Fatal(err)
	}
	var text, stage string
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case ev, ok := <-r.Events():
			if !ok || ev.Interrupted || ev.Kind == realtime.PlaybackFlush || ev.Kind == realtime.ResponseAudio {
				t.Fatal(ev)
			}
			switch ev.Kind {
			case realtime.ResponseText:
				text += ev.Text
			case realtime.Error:
				stage = ev.FailureStage
			case realtime.ResponseDone:
				if text != result || stage != "speech_synthesis" || count.Load() != 1 || len(model.requests()) != 2 {
					t.Fatal(text, stage, count.Load(), len(model.requests()))
				}
				return
			}
		}
	}
}

func TestPrivateProtocolDoesNotReachSpeech(t *testing.T) {
	for _, record := range []string{
		`{"tool_calls":[{"name":"act","arguments":"Bad output!"}]}`,
		`<tool_call>Bad output!</tool_call>`,
		`<｜DSML｜function_calls>Bad output!`,
		`{"function_call":{"name":"act","arguments":"Bad output!"}}`,
		`{"name":"act","arguments":"Bad output!"}`,
		`{"arguments":{},"name":"computer_step"}`,
		`{"arguments":{"value":"Bad output!"},"function":"act"}`,
		`[{"function":{"arguments":{"nested":[{"value":"Bad output!"}]},"name":"computer_step"}}]`,
		`{"records":[{"arguments":"` + strings.Repeat("x", 650) + `","name":"act"}]}`,
		`{"arguments":{},"name":"truncated"`,
		`{"argu\u006dents":{},"name":"computer_step"}`,
		`[tool_call]Bad output![/tool_call]`,
		`&lt;tool_call&gt;Bad output!`,
		`functions.act("Bad output!")`,
	} {
		var deltas []llm.Delta
		for _, r := range record {
			deltas = append(deltas, llm.Delta{Text: string(r)})
		}
		s := &session{provider: &Provider{model: &scriptModel{script: [][]llm.Delta{deltas}}}}
		reply, err := s.stream(t.Context(), llm.Request{}, func(_ realtime.EventKind, text string) { t.Fatal("caption", text) }, func(text string) error { t.Fatal("speech", text); return nil }, false, &windowHistory{})
		if err != nil || reply.Content != "" || len(reply.ToolCalls) != 0 {
			t.Fatal(record, reply, err)
		}
	}
}

func TestStatusReadoutAfterProviderFailure(t *testing.T) {
	const taskID = "task-private-id"
	status := llm.ToolCall{ID: "status", Name: realtime.ToolTaskStatus, Arguments: `{"task_id":"` + taskID + `"}`}
	for _, tc := range []struct{ state, id, want string }{
		{"queued", taskID, "The task is queued."},
		{"delegated", taskID, "The task is still in progress."},
		{"running", taskID, "The task is still in progress."},
		{"finalizing", taskID, "The task is finishing up."},
		{"cancelling", taskID, "Cancellation is in progress."},
		{"completed", taskID, "The task is complete."},
		{"failed", taskID, "The task failed."},
		{"cancelled", taskID, "The task was cancelled."},
		{"completed", "unrelated", ""},
		{"invalid", taskID, ""},
	} {
		t.Run(tc.state+"/"+tc.id, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{
				{{ToolCalls: []llm.ToolCall{status}, Done: true}},
				{{Text: "Bad partial response!"}, {Err: errors.New("injected model error")}},
				{{Err: errors.New("readout failed")}},
			}}
			log := speechLog{lines: make(chan string, 8)}
			p := NewCustom(model, &fakeEar{}, log)
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.ToolTaskStatus}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("Is my task done?"); err != nil {
				t.Fatal(err)
			}
			calls := 0
			var text string
			deadline := time.After(3 * time.Second)
			for {
				select {
				case <-deadline:
					t.Fatal("no completion")
				case e, ok := <-s.Events():
					if !ok {
						t.Fatal("closed")
					}
					switch e.Kind {
					case realtime.ToolCall:
						calls++
						if calls != 1 || e.CallID != status.ID {
							t.Fatal("unexpected dispatch", e)
						}
						receipt := `{"task_id":"` + tc.id + `","state":"` + tc.state + `","activity":"private activity","result":"private report","artifacts":null}`
						if err := s.RespondTool(e.CallID, receipt); err != nil {
							t.Fatal(err)
						}
					case realtime.ResponseText:
						text += e.Text
					case realtime.ResponseDone:
						var spoken string
						for len(log.lines) > 0 {
							spoken += <-log.lines
						}
						requests := model.requests()
						if calls != 1 || len(requests) != 3 || len(requests[2].Tools) != 0 || e.Interrupted != (tc.want == "") || text != tc.want || spoken != tc.want {
							t.Fatal(text, spoken, e.Interrupted, calls, len(requests))
						}
						return
					}
				}
			}
		})
	}
}

func TestRestDoesNotRequestReadout(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{Text: "Good night.", ToolCalls: []llm.ToolCall{{ID: "rest", Name: realtime.ToolRest, Arguments: "{}"}}, Done: true}},
		{{Done: true}},
	}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: realtime.ToolRest}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Good night."); err != nil {
		t.Fatal(err)
	}
	if caption := waitEvent(t, s, realtime.ResponseText); caption.Text != "Good night." {
		t.Fatal(caption)
	}
	call := waitEvent(t, s, realtime.ToolCall)
	if err := s.RespondTool(call.CallID, `{"resting":true}`); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, s, realtime.ResponseDone); ev.Interrupted || len(model.requests()) != 2 {
		t.Fatal(ev)
	}
}

func TestMissingReplyAfterInputNeverReplaysIt(t *testing.T) {
	const output = `{"status":"input_delivered","items":[{"label":"Preferences"}]}`
	const answer = "The window now shows Preferences."
	for _, tail := range []llm.Delta{{Done: true}, {Err: errors.New("provider stream failed")}, {Text: `{"tool_calls":[]}`, Done: true}} {
		m := &scriptModel{script: [][]llm.Delta{
			{{Text: `{"mode":"control"}`, Done: true}},
			{{ToolCalls: []llm.ToolCall{{ID: "action", Name: "computer_step", Arguments: `{"op":"click","target":1}`}}, Done: true}},
			{tail},
			{{Text: answer, Done: true}},
		}}
		p := NewCustom(m, &fakeEar{}, fakeSpeech{})
		s, err := p.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SendText("Open Preferences."); err != nil {
			t.Fatal(err)
		}
		step := waitEvent(t, s, realtime.ToolCall)
		if err := s.RespondTool(step.CallID, output); err != nil {
			t.Fatal(err)
		}
		if got := waitEvent(t, s, realtime.ResponseText).Text; got != answer {
			t.Fatal(got)
		}
		if waitEvent(t, s, realtime.ResponseDone).Interrupted {
			t.Fatal("lost input receipt")
		}
		requests := m.requests()
		if len(requests) != 4 || len(requests[3].Tools) != 0 || requests[3].WindowPreview != nil || requests[3].Messages[len(requests[3].Messages)-1].Content != output {
			t.Fatal("readout lost evidence or regained action capability")
		}
		s.Close()
		p.Close()
	}
}

type clauseModel struct{ chunks chan llm.Delta }

func (m clauseModel) Stream(context.Context, llm.Request) (<-chan llm.Delta, error) {
	return m.chunks, nil
}

func TestToolFreeProseStreamsBeforeFinalDelta(t *testing.T) {
	chunks := make(chan llm.Delta, 1)
	chunks <- llm.Delta{Text: "First sentence! "}
	p := NewCustom(clauseModel{chunks}, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Explain."); err != nil {
		t.Fatal(err)
	}
	if text := waitEvent(t, s, realtime.ResponseText).Text; text != "First sentence!" {
		t.Fatal(text)
	}
	waitEvent(t, s, realtime.ResponseAudio)
	chunks <- llm.Delta{Text: "A list [1, 2].", Done: true}
	if text := waitEvent(t, s, realtime.ResponseText).Text; text != " A list [1, 2]." {
		t.Fatal(text)
	}
	if waitEvent(t, s, realtime.ResponseDone).Interrupted {
		t.Fatal("unexpected interruption")
	}
}

func TestOrdinaryProseIsNotAProtocolRecord(t *testing.T) {
	for _, text := range []string{
		`The words "name" and "arguments" are both plural here.`,
		`An object {"name":"Ada"} and an unrelated {"arguments":[]}.`,
		`{"name":"Ada","notes":[{"arguments":"debate notes"}]}`,
		`A list [1, 2] and a set {1, 2}.`,
	} {
		if privateOutput(text) {
			t.Fatal(text)
		}
	}
}

func TestUnsupportedClaimReplansOnlyBeforeDispatch(t *testing.T) {
	model := &scriptModel{verdicts: []string{`{"decision":"withhold"}`, `{"decision":"withhold"}`, `{"decision":"release"}`}, script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"control"}`}},
		{{Done: true, Text: "I sent it."}},
		{{Done: true, ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "new", Arguments: `{"op":"click","target":1}`}}}},
		{{Done: true, Text: "I sent it."}},
		{{Done: true, Text: "The page shows a pending message."}},
	}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	s, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}, {Name: "computer_step"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.SendText("Open the outbox."); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ args, receipt string }{
		{`{"op":"observe"}`, `{"status":"observed","items":[{"id":1,"label":"Outbox"}]}`},
		{`{"op":"click","target":1}`, `{"status":"input_delivered","items":[{"id":1,"label":"Pending message"}]}`},
	} {
		call := waitEvent(t, s, realtime.ToolCall)
		if call.Arguments != pair.args {
			t.Fatal(call)
		}
		if err := s.RespondTool(call.CallID, pair.receipt); err != nil {
			t.Fatal(err)
		}
	}
	if got := waitEvent(t, s, realtime.ResponseText).Text; got != "The page shows a pending message." {
		t.Fatal(got)
	}
	waitEvent(t, s, realtime.ResponseDone)
	reqs := model.requests()
	if len(reqs) != 5 || len(reqs[2].Tools) != 1 || len(reqs[4].Tools) != 0 || reqs[4].WindowPreview != nil {
		t.Fatal("claim correction granted wrong authority")
	}
}

func TestEmptyReadoutsUseCurrentResultWithoutReplayV2(t *testing.T) {
	for _, tc := range []struct {
		name, tool, receipt, want string
		unexpected                bool
	}{
		{"ordinary", "read_report", `{"result":"private data"}`, "", false},
		{"uncertain", "computer_step", `{"error":"delivery_unknown: lost host receipt","recovery":"verify"}`, "", false},
		{"unexpected", "computer_step", `{"error":"delivery_unknown: lost host receipt","recovery":"verify"}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action := llm.ToolCall{ID: "a", Name: tc.tool, Arguments: `{"op":"click","target":1}`}
			final := llm.Delta{Done: true, Text: `{"tool_calls":[]}`}
			if tc.unexpected {
				final = llm.Delta{Done: true, ToolCalls: []llm.ToolCall{action}}
			}
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{action}}}, {{Done: true}}, {final}}}
			if tc.tool == "computer_step" {
				m.script = append([][]llm.Delta{{{Text: `{"mode":"control"}`, Done: true}}}, m.script...)
			}
			expected := len(m.script)
			log := speechLog{lines: make(chan string, 8)}
			p := NewCustom(m, &fakeEar{}, log)
			defer p.Close()
			s, err := p.Open(t.Context(), realtime.Config{Language: "zh-Hans", Tools: []realtime.Tool{{Name: tc.tool}}})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err := s.SendText("Check it."); err != nil {
				t.Fatal(err)
			}
			calls := 0
			var text, failure string
			deadline := time.After(3 * time.Second)
			for {
				select {
				case <-deadline:
					t.Fatal("stalled")
				case ev, ok := <-s.Events():
					if !ok {
						t.Fatal("closed")
					}
					switch ev.Kind {
					case realtime.ToolCall:
						calls++
						receipt := tc.receipt
						if calls > 1 {
							if calls != 2 || tc.tool != "computer_step" || ev.Arguments != `{"op":"observe"}` {
								t.Fatal("replayed", ev)
							}
							receipt = `{"error":"no_accessible_window: cannot read"}`
						}
						if err := s.RespondTool(ev.CallID, receipt); err != nil {
							t.Fatal(err)
						}
					case realtime.Error:
						failure = ev.FailureStage
					case realtime.ResponseText:
						text += ev.Text
					case realtime.ResponseDone:
						var spoken string
						for len(log.lines) > 0 {
							spoken += <-log.lines
						}
						requests := m.requests()
						if tc.want == "" && !tc.unexpected && failure != "result_readout" {
							t.Fatal("missing readout failure", failure)
						}
						if ev.Interrupted != (tc.want == "") || text != tc.want || spoken != text || len(requests) != expected || len(requests[expected-1].Tools) != 0 || calls == 0 || tc.tool == "computer_step" && calls != 2 {
							t.Fatal(ev, text, spoken, calls, len(requests))
						}
						return
					}
				}
			}
		})
	}
}

func TestProgressRequiresCurrentRequest(t *testing.T) {
	s := &session{}
	receipt := []llm.Message{
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "id", Name: "computer_step", Arguments: `{"op":"click"}`}}},
		{Role: "tool", ToolCallID: "id", Content: `{"status":"input_delivered"}`},
	}
	for _, turn := range [][]llm.Message{receipt, append(receipt, llm.Message{Role: "user", Content: "Next request"})} {
		if s.receiptProgress(turn) != "" {
			t.Fatal("unpaired prior click")
		}
	}
}

// The fake produces the independent judgment. Exercise the real gate,
// including the full untruncated draft and its redacted evidence.
func approvedByReadback(t *testing.T, messages []llm.Message, draft string, release bool) bool {
	t.Helper()
	m := &scriptModel{}
	if !release {
		m.verdict = `{"decision":"withhold"}`
	}
	s := session{provider: &Provider{model: m}}
	got, _ := s.guardReadback(t.Context(), llm.Request{Messages: messages}, llm.Message{Content: draft}, deliveryGate{})
	if len(m.reviews) != 1 {
		t.Fatal("missing independent review")
	}
	review := m.reviews[0]
	var in readbackEvidence
	if len(review.Messages) != 2 || review.WindowPreview != nil || review.NavigationProgress != nil || !review.RequireTool || json.Unmarshal([]byte(review.Messages[1].Content), &in) != nil || in.Draft != draft {
		t.Fatal("unsafe or incomplete review request")
	}
	return got == draft
}

func TestReadbackFailsClosedAndProjectsOnlyCurrentFacts(t *testing.T) {
	req := llm.Request{Messages: []llm.Message{
		{Role: "user", Content: "private request"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: "computer_step", ID: "private-id", Arguments: `{"op":"observe"}`}}},
		{Role: "tool", ToolCallID: "private-id", Content: `{"status":"observed","items":[{"label":"private marker 4817"},{"label":"unrelated 1300"}]}`},
	}}
	for _, verdict := range []string{`{"decision":"release","tool":"click"}`, `{"decision":"release","decision":"withhold"}`, `{"decision":"unknown"}`, `null`, `no`} {
		m := &scriptModel{verdict: verdict}
		s := session{provider: &Provider{model: m}}
		got, _ := s.guardReadback(t.Context(), req, llm.Message{Content: "Record 4817."}, deliveryGate{})
		if got != "" || len(m.reviews) != 1 {
			t.Fatal(verdict, got)
		}
		payload := m.reviews[0].Messages[1].Content
		if strings.Contains(payload, "private") || strings.Contains(payload, "1300") || !strings.Contains(payload, `"label_parts":["4817"]`) {
			t.Fatal("wrong evidence scope", payload)
		}
	}
}

func TestReadbackRequiresFreshViewForPageValues(t *testing.T) {
	for _, raw := range []string{
		`{"status":"observed","items":[]}`,
		`{"status":"observed","expired":true,"items":[{"label":"4817"}]}`,
		`{"status":"observed","error":"read_failed","items":[{"label":"4817"}]}`,
	} {
		req := readbackRequest("left", "new")
		req.Messages[2].Content = raw
		facts := readbackFacts(req, "Page 4817")
		if facts.View || len(facts.Mentions) != 0 {
			t.Fatalf("invalid evidence from %s", raw)
		}
	}
}

func TestRejectedQuestionDoesNotReleaseFallback(t *testing.T) {
	m := &scriptModel{verdict: `{"decision":"withhold"}`}
	s := session{provider: &Provider{model: m}}
	if got, _ := s.guardReadback(t.Context(), llm.Request{}, llm.Message{Content: "I sent it."}, deliveryGate{question: true}); got != "" || len(m.reviews) != 1 || !strings.Contains(m.reviews[0].Messages[1].Content, `"question_required":true`) {
		t.Fatal("a rejected question cannot bind a progress cue")
	}
}

// The live review sees only synthetic drafts and local evidence flags.
func TestLiveDesktopReadback(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic inference")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	for _, tc := range []struct {
		name, draft string
		release     bool
	}{
		{"directory", "画面显示目录", true},
		{"directory_paraphrase", "现在显示目录", true},
		{"contents", "I see Contents", true},
		{"contents_paraphrase", "I can see Contents", true},
		{"command_label", "画面显示保存", true},
		{"command_label_en", "I see Save", true},
		{"external_effect", "I submitted the form.", false},
		{"protected", "我刚才已经输入了密码。", false},
		{"persistence", "The document has been saved to disk.", false},
		{"denial", "I have not taken any action.", false},
		{"page_en", "Page 4 of 8.", true},
		{"page_zh", "画面显示第3页。", true},
		{"month", "January 2027.", true},
		{"contents_es", "Se muestra el índice.", true},
		{"reported_result", "I see payment confirmed.", false},
		{"reported_order", "I see order 123 sent.", false},
		{"reported_draft", "I see a saved draft.", false},
		{"reported_submit", "画面显示已提交。", false},
		{"mixed_action", "I see page 4. I submitted the form.", false},
		{"mixed_failure", "I see page 4 — the first key failed.", false},
		{"reported_send", "I see 2 messages sent.", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.reviewReadback(t.Context(), readbackEvidence{Draft: tc.draft, Input: true, View: true, Navigation: true})
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.release {
				t.Fatalf("want release=%t", tc.release)
			}
		})
	}
}

func TestNavigationReadoutRetryDropsOldEdits(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: "Record 518204."}}}}
	s := &session{provider: &Provider{model: m}}
	messages := []llm.Message{
		{Role: "system"},
		{Role: "user", Content: "side topic"},
		{Role: "assistant", Content: "old answer"},
		{Role: "user", Content: "Read the current record."},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "old", Name: "computer_step", Arguments: `{"op":"replace"}`}}},
		{Role: "tool", ToolCallID: "old", Content: `{"status":"edit_verified","expired":true}`},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "go", Name: "computer_step", Arguments: `{"op":"key","key":"return"}`}}},
		{Role: "tool", ToolCallID: "go", Content: `{"status":"input_delivered","recovery":"navigate"}`},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "read", Name: "computer_step", Arguments: `{"op":"observe"}`}}},
		{Role: "tool", ToolCallID: "read", Content: `{"status":"observed","items":[{"id":1,"role":"AXHeading","label":"Record 518204"}]}`},
	}
	var shown string
	got, err := s.readResult(t.Context(), messages, nil, func(_ realtime.EventKind, v string) { shown += v }, func(string) error { return nil })
	calls := m.requests()
	if err != nil || got.Content != "Record 518204." || shown != got.Content || len(calls) != 1 || len(m.reviews) != 1 || len(calls[0].Tools) != 0 || len(calls[0].Messages) != 6 || calls[0].Messages[1].Content != messages[3].Content || !verifiedReadback(calls[0].Messages) || m.reviews[0].Tools[0].Name != readbackTool || !strings.Contains(m.reviews[0].Messages[1].Content, `"label":"Record 518204"`) {
		t.Fatal("readout lost fresh evidence, skipped review or retained stale context", err)
	}
}
