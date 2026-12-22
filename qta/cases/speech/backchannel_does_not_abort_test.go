package speech

import (
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A live reply is playing and the user says "uh-huh".
// Goal: The backchannel does not abort the reply or start another model turn.
// Flow:
// 1. Open a spoken response and send a backchannel final.
// 2. Wait out the arbitration window. Expected: the live response is not aborted and only the tool-free listener decision ran.
// Value: "uh-huh" carries the reply that is already playing.
func TestBackchannelDoesNotAbortLiveResponse(t *testing.T) {
	catalog.Bind(t, "speech.backchannel-does-not-abort")
	const backchannel = "uh-huh"
	qt.Step(t, "Open a spoken response and send a backchannel final.")
	window := requireWindow(t)
	session, ear, model := openSpokenResponse(t)
	model.mu.Lock()
	model.script = [][]llm.Delta{{{Done: true, Text: `{"listening":true}`}}}
	model.mu.Unlock()
	stream := ear.latest()
	stream.events <- application.HearingEvent{Kind: application.SpeechStarted}
	stream.events <- application.HearingEvent{Kind: application.SpeechPartial, Text: backchannel}
	stream.events <- application.HearingEvent{Kind: application.SpeechFinal, Text: backchannel}

	qt.Step(t, "Wait out the arbitration window.")
	rejectInterrupt(t, session, window+50*time.Millisecond)
	requests := model.requests()
	qt.Equal(t, "only the tool-free listener decision ran", len(requests), 2)
	qt.Equal(t, "no action tools", len(requests[1].Tools), 0)
}
