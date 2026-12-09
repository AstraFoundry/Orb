package speech

import (
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A live reply is playing and the ear reports a speech blip that is abandoned.
// Goal: The blip does not abort the reply or start another model turn.
// Flow:
// 1. Open a spoken response and send SpeechStarted then SpeechAbandoned.
// 2. Wait out the arbitration window. Expected: the live response is not aborted and the model still has one request.
// Value: A blip of noise does not cut off the reply.
func TestSpeechBlipDoesNotAbortLiveResponse(t *testing.T) {
	catalog.Bind(t, "speech.blip-does-not-abort")
	qt.Step(t, "Open a spoken response and send SpeechStarted then SpeechAbandoned.")
	window := requireWindow(t)
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechAbandoned}

	qt.Step(t, "Wait out the arbitration window.")
	rejectInterrupt(t, session, window+50*time.Millisecond)
	qt.Equal(t, "the model still has one request", len(model.requests()), 1)
}
