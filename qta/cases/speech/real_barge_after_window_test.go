package speech

import (
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/realtime"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A live reply is playing and the user starts a real utterance.
// Goal: Onset waits out the 200ms window, then interrupts without waiting for trailing silence. A later final starts the new turn.
// Flow:
// 1. Open a spoken response and send SpeechStarted. Expected: the reply is still playing through the first half of the window, and the model still has one request.
// 2. Let the window end with no final. Expected: the reply is interrupted.
// 3. Send a real final. Expected: the new turn contains that final.
// Value: A real interruption replaces the reply when the provisional window ends, not after end-of-turn silence.
func TestRealBargeAfterWindowInterrupts(t *testing.T) {
	catalog.Bind(t, "speech.real-barge-after-window-interrupts")
	qt.Step(t, "Open a spoken response and send SpeechStarted.")
	window := requireWindow(t)
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	rejectInterrupt(t, session, window/2)
	qt.Equal(t, "the model still has one request", len(model.requests()), 1)

	qt.Step(t, "Let the window end with no final.")
	interrupted := false
	timer := time.NewTimer(window + 400*time.Millisecond)
	defer timer.Stop()
	for !interrupted {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session event stream closed")
			}
			if ev.Kind == realtime.Error {
				t.Fatal(ev.Text)
			}
			if ev.Kind == realtime.ResponseDone && ev.Interrupted {
				interrupted = true
			}
		case <-timer.C:
			qt.True(t, "the reply is interrupted when the window ends", false)
			return
		}
	}
	qt.True(t, "the reply is interrupted", interrupted)

	qt.Step(t, "Send a real final.")
	const request = "stop and do the other one"
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: request}
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for len(model.requests()) < 2 {
		select {
		case ev, ok := <-session.Events():
			if !ok {
				t.Fatal("session event stream closed")
			}
			if ev.Kind == realtime.Error {
				t.Fatal(ev.Text)
			}
		case <-deadline.C:
			qt.True(t, "the new turn contains that final", false)
			return
		}
	}
	reqs := model.requests()
	last := reqs[len(reqs)-1]
	qt.Equal(t, "the new turn contains that final", last.Messages[len(last.Messages)-1].Content, request)
}
