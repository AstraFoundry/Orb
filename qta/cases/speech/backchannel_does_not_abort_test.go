package speech

import (
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/realtime"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A live reply is playing and the user says "uh-huh".
// Goal: The backchannel does not abort the reply or start another model turn.
// Flow:
// 1. Open a spoken response and send a backchannel final.
// 2. Wait out the arbitration window. Expected: the live response is not aborted and the model still has one request.
// Value: "uh-huh" carries the reply that is already playing.
func TestBackchannelDoesNotAbortLiveResponse(t *testing.T) {
	catalog.Bind(t, "speech.backchannel-does-not-abort")
	const backchannel = "uh-huh"
	qt.Step(t, "Open a spoken response and send a backchannel final.")
	qt.True(t, "uh-huh is a backchannel", realtime.IsBackchannel(backchannel))
	window := requireWindow(t)
	session, ear, model := openSpokenResponse(t)
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechPartial, Text: backchannel}
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: backchannel}

	qt.Step(t, "Wait out the arbitration window.")
	rejectInterrupt(t, session, window+50*time.Millisecond)
	qt.Equal(t, "the model still has one request", len(model.requests()), 1)
}
