package speech

import (
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/realtime"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A live reply is playing and the user then asks for something else.
// Goal: Onset alone waits out the window, and the later final interrupts and starts a new turn.
// Flow:
// 1. Open a spoken response and send SpeechStarted. Expected: the reply is still playing and the model still has one request.
// 2. Wait out the window and send a real final. Expected: the reply is interrupted and the new turn contains that final.
// Value: A real interruption replaces the reply only after the provisional window.
func TestRealBargeAfterWindowInterrupts(t *testing.T) {
	catalog.Bind(t, "speech.real-barge-after-window-interrupts")
	qt.Step(t, "Open a spoken response and send SpeechStarted.")
	window := requireWindow(t)
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	rejectInterrupt(t, session, window/2)
	qt.Equal(t, "the model still has one request", len(model.requests()), 1)

	qt.Step(t, "Wait out the window and send a real final.")
	time.Sleep(window)
	const request = "stop and do the other one"
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: request}
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	interrupted := false
	for !interrupted || len(model.requests()) < 2 {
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
			qt.True(t, "the reply is interrupted and the new turn contains that final", false)
			return
		}
	}
	qt.True(t, "the reply is interrupted", interrupted)
	reqs := model.requests()
	last := reqs[len(reqs)-1]
	qt.Equal(t, "the new turn contains that final", last.Messages[len(last.Messages)-1].Content, request)
}
