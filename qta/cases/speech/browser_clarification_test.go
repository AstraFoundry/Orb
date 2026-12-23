package speech

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A speaker corrects a browser destination during an unfinished input review.
// Goal: Preserve the intended browser without carrying an input, stale observation or approval.
// Flow:
// 1. Prepare independent navigation, lost receipt and cancellation trials.
// 2. Open Cascade with scripted recognition and a disposable browser. Expected: Safari is selected once and the first edit awaits review.
// 3. Interrupt the edit and correct the destination once or twice. Expected: the old edit expires and a tool-free clarification is spoken for the latest correction.
// 4. Answer the question and finish the response. Expected: refusal prevents a later stale confirmation, or a fresh view leads to one corrected navigation even when its receipt is lost.
// 5. Check the browser state and close the session. Expected: the old destination was never submitted.
// Value: A correct spoken reply alone cannot pass when navigation failed or was repeated.
func TestBrowserClarification(t *testing.T) {
	catalog.Bind(t, "speech.browser-clarification")
	qt.Step(t, "Prepare independent navigation, lost receipt and cancellation trials.")
	for _, trial := range []string{"navigate", "verify", "cancel", "park", "applied", "replay"} {
		t.Run(trial, func(t *testing.T) {
			noAction := trial == "cancel" || trial == "park"
			qt.Step(t, "Open Cascade with scripted recognition and a disposable browser.")
			const (
				request    = "Open the Vela catalog in Safari."
				correction = "I meant Vega, with a G."
				question   = "The Vega catalog in Safari?"
				bundle     = "com.apple.Safari"
				result     = "The Vega catalog is visible."
			)
			call := func(id, name, args string) []llm.Delta {
				return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: id, Name: name, Arguments: args}}}}
			}
			model := &scriptModel{script: [][]llm.Delta{
				call("first", "select_context", `{"mode":"control","activate_app":"Safari"}`),
				call("old", "computer_step", `{"op":"type","target":1,"text":"Vela"}`),
			}}
			const priorQuestion = "The Vera catalog in Safari?"
			if trial == "verify" {
				model.script = append(model.script,
					call("prior", "select_context", `{"mode":"clarify_desktop","correction":true}`),
					[]llm.Delta{{Text: priorQuestion, Done: true}}, call("check", "review_readback", `{"decision":"release"}`))
			}
			model.script = append(model.script,
				call("repair", "select_context", `{"mode":"clarify_desktop","correction":true}`),
				[]llm.Delta{{Text: question, Done: true}}, call("check", "review_readback", `{"decision":"release"}`))
			beforeAnswer := len(model.script)
			if noAction {
				decline, later := "cancel_desktop", "conversation"
				if trial == "park" {
					// Even if the selector misses the cancellation, a later
					// assent must not revive the spent question.
					decline, later = "conversation", "continue_desktop"
				}
				model.script = append(model.script,
					call("decline", "select_context", fmt.Sprintf(`{"mode":%q}`, decline)),
					[]llm.Delta{{Text: "Understood.", Done: true}},
					call("review-decline", "review_draft", `{"decision":"release"}`),
					call("stale", "select_context", fmt.Sprintf(`{"mode":%q}`, later)),
					[]llm.Delta{{Text: "What did you mean?", Done: true}},
					// A previous desktop receipt requires passive review even
					// when the active task and its approval were discarded.
					call("review-later", "review_draft", `{"decision":"release"}`))
			} else if trial == "replay" {
				model.script = append(model.script,
					call("confirm", "select_context", `{"mode":"continue_desktop"}`),
					call("renumbered", "computer_step", `{"op":"type","target":9,"text":"Vela"}`),
					[]llm.Delta{{Text: "I could not verify the earlier input.", Done: true}},
					call("review", "review_readback", `{"decision":"release"}`))
			} else {
				edit := `{"op":"type","target":9,"text":"Vega"}`
				if trial == "applied" {
					edit = `{"op":"replace","target":9,"old":"Vela","text":"Vega"}`
				}
				model.script = append(model.script,
					call("confirm", "select_context", `{"mode":"continue_desktop"}`),
					call("corrected", "computer_step", edit),
					call("submit", "computer_step", `{"op":"key","key":"return"}`),
					[]llm.Delta{{Text: result, Done: true}},
					call("review", "review_readback", `{"decision":"release"}`))
			}
			ear, voice := &fakeEar{}, &fakes.Speech{}
			provider := cascade.QTAProvider(model, ear, voice)
			t.Cleanup(provider.Close)
			s, err := provider.Open(t.Context(), realtime.Config{Language: "en", Tools: []realtime.Tool{{Name: "computer_step"}, {Name: realtime.AnnotateScreen}}})
			qt.NoError(t, "open voice session", err)
			if err != nil {
				return
			}
			t.Cleanup(func() { qt.NoError(t, "close session", s.Close()) })
			say := func(text string) {
				ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: text}
			}
			var field string
			var submissions []string
			next := func(op string) (realtime.Event, protocol.ComputerStep) {
				t.Helper()
				ev := waitEvent(t, s, realtime.ToolCall)
				qt.Equal(t, "only browser operations", ev.Tool, "computer_step")
				var step protocol.ComputerStep
				qt.NoError(t, "decode browser proposal", json.Unmarshal([]byte(ev.Arguments), &step))
				qt.Equal(t, "operation order", step.Op, op)
				// Field 1 stays in review until interrupted. Only field 9
				// exists on the refreshed page after that conversation.
				if step.Target == 9 && (step.Op == "type" && field == "" || step.Op == "replace" && step.Old == field) {
					field = step.Text
				}
				if step.Op == "key" && step.Key == "return" && step.Target == 0 {
					submissions = append(submissions, field)
				}
				return ev, step
			}
			reply := func(ev realtime.Event, receipt string) {
				qt.NoError(t, "accept current browser receipt", s.RespondTool(ev.CallID, receipt))
			}
			finish := func(asking bool) {
				ev := waitEvent(t, s, realtime.ResponseDone)
				qt.True(t, "response completed without interruption", !ev.Interrupted)
				qt.Equal(t, "only the question expects a short answer", ev.AwaitingClarification, asking)
			}
			say(request)
			launch, _ := next("open_app")
			qt.Equal(t, "named browser", launch.RequestedApp, "Safari")
			qt.True(t, "opening is intermediate", launch.ContinueApp)
			reply(launch, `{"status":"app_frontmost","app":"com.apple.Safari"}`)
			read, _ := next("observe")
			read.Observation.Surface.Store(19)
			reply(read, `{"status":"observed","app":"com.apple.Safari","items":[{"id":1,"role":"AXTextField","focused":true,"label":"private-old-caption"}]}`)
			old, pending := next("type")
			if trial == "applied" {
				// The input reached the page but its receipt was lost.
				field = pending.Text
			}

			qt.Step(t, "Interrupt the edit and correct the destination once or twice.")
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechStarted}
			qt.True(t, "pending browser review was interrupted", waitEvent(t, s, realtime.ResponseDone).Interrupted)
			spoken := question
			if trial == "verify" {
				say("I meant Vera.")
				finish(true)
				spoken = priorQuestion + question
			}
			say(correction)
			finish(true)
			qt.True(t, "late receipt rejected", s.RespondTool(old.CallID, `{"status":"edit_verified"}`) != nil)
			qt.Equal(t, "only the specific clarifications were spoken", strings.Join(voice.Texts, ""), spoken)
			reqs := model.requests()
			qt.Equal(t, "only selector and clarification after interruption", len(reqs), beforeAnswer)
			if len(reqs) != beforeAnswer {
				return
			}
			qt.Equal(t, "clarification cannot execute", len(reqs[beforeAnswer-2].Tools), 0)
			reviewQuestion := reqs[beforeAnswer-1]
			qt.True(t, "question review cannot act", len(reviewQuestion.Tools) == 1 && reviewQuestion.Tools[0].Name == "review_readback")

			qt.Step(t, "Answer the question and finish the response.")
			if noAction {
				say("Forget the entire operation.")
				finish(false)
				say("その通りです。")
				finish(false)
				requests := model.requests()
				if len(requests) != beforeAnswer+6 {
					t.Fatalf("missing late selector or reply after cancellation, got %d requests", len(requests)-beforeAnswer)
				}
				qt.Equal(t, "late confirmation has no tools", len(requests[beforeAnswer+4].Tools), 0)
				if tools := requests[beforeAnswer+5].Tools; len(tools) != 1 || tools[0].Name != "review_draft" {
					t.Fatal("only a passive reviewer may follow the late reply")
				}
				var late struct{ Desktop *struct{ Paused bool } }
				qt.NoError(t, "inspect the late confirmation context", json.Unmarshal([]byte(requests[beforeAnswer+3].Messages[1].Content), &late))
				if trial == "cancel" {
					qt.True(t, "cancellation removed the task", late.Desktop == nil)
				} else {
					qt.True(t, "the question was parked", late.Desktop != nil && late.Desktop.Paused)
				}
			} else {
				say("その通りです。")
				fresh, _ := next("observe")
				qt.Equal(t, "observe the original browser only", fresh.ExpectedApp, bundle)
				qt.Equal(t, "observe the original window only", fresh.ExpectedSurface, uint32(19))
				fresh.Observation.Surface.Store(19)
				reply(fresh, fmt.Sprintf(`{"status":"observed","app":"com.apple.Safari","items":[{"id":9,"role":"AXTextField","focused":true,"value":%q}]}`, field))
				if trial == "replay" {
					finish(false)
					requests := model.requests()
					qt.Equal(t, "a replay cannot request more input", len(requests[len(requests)-2].Tools), 0)
					qt.Equal(t, "a renumbered replay never reaches the field", field, "")
				} else {
					op := "type"
					if trial == "applied" {
						op = "replace"
					}
					edit, step := next(op)
					qt.Equal(t, "the new field is used", step.Target, 9)
					reply(edit, fmt.Sprintf(`{"status":"edit_verified","app":"com.apple.Safari","items":[{"id":9,"role":"AXTextField","value":%q,"focused":true}]}`, field))
					send, key := next("key")
					qt.Equal(t, "Return has no element target", key.Target, 0)
					qt.Equal(t, "submit the browser field", key.Key, "return")
					if trial == "verify" {
						reply(send, `{"error":"delivery_unknown","recovery":"verify"}`)
					} else {
						reply(send, `{"status":"input_delivered","recovery":"navigate"}`)
					}
					check, _ := next("observe")
					page := strings.Join(submissions, ",")
					reply(check, fmt.Sprintf(`{"status":"observed","app":"com.apple.Safari","items":[{"id":14,"role":"AXHeading","label":%q}]}`, page+" catalog"))
					finish(false)
					requests := model.requests()
					review := requests[len(requests)-1]
					qt.True(t, "the readback review has no action authority", len(review.Tools) == 1 && review.Tools[0].Name == "review_readback")
					final := requests[len(requests)-2]
					qt.True(t, "answer uses the refreshed result", strings.Contains(final.Messages[len(final.Messages)-1].Content, page+" catalog"))
					if trial == "verify" {
						qt.Equal(t, "no tools after uncertain delivery", len(final.Tools), 0)
					}
					qt.True(t, "the correction reached the answer", strings.HasSuffix(strings.Join(voice.Texts, ""), result))
				}
			}

			qt.Step(t, "Check the browser state and close the session.")
			want := "Vega"
			if noAction || trial == "replay" {
				want = ""
			}
			qt.Equal(t, "complete submission history", strings.Join(submissions, ","), want)
			requests := model.requests()
			var input struct {
				Desktop struct{ Request, Update, App, Question, Progress string }
			}
			qt.NoError(t, "read the selector context for the short reply", json.Unmarshal([]byte(requests[beforeAnswer].Messages[1].Content), &input))
			qt.Equal(t, "original request survives interruption", input.Desktop.Request, request)
			qt.True(t, "latest revision survives clarification", strings.HasSuffix(input.Desktop.Update, correction))
			qt.Equal(t, "question belongs to the latest candidate", input.Desktop.Question, question)
			qt.Equal(t, "browser binding comes from the receipt", input.Desktop.App, bundle)
			qt.Equal(t, "delivery is uncertain until a new action is verified", input.Desktop.Progress, "delivery_unknown")
			for _, req := range requests[2:] {
				for _, msg := range req.Messages {
					qt.True(t, "no stale browser data", !strings.Contains(msg.Content, "private-old-caption"))
				}
			}
		})
	}
}
