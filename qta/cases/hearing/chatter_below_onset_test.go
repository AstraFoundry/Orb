package hearing

import (
	"testing"
	"time"

	"orb.local/core/application"
	hear "orb.local/orbd/infrastructure/hearing"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: Voice activity can flag background noise that never reaches onset.
// Goal: Chatter does not start a turn, and a later real onset still does.
// Flow:
// 1. Feed two short speech bursts and the silence between them, then a full silence. Expected: no SpeechStarted.
// 2. Feed a real onset with "hello". Expected: SpeechStarted and SpeechPartial "hello".
// Value: Noise that never becomes a turn cannot latch the next utterance.
func TestChatterBelowOnsetThenRealStart(t *testing.T) {
	catalog.Bind(t, "hearing.chatter-below-onset")
	var st hear.QTATurn
	now := time.Unix(0, 0)
	rate := hear.QTATurnRate()
	chunks := []struct {
		speech bool
		n      int
	}{
		{true, rate * 50 / 1000},
		{false, rate * 200 / 1000},
		{true, rate * 40 / 1000},
		{false, hear.QTASilenceSamples()},
	}

	qt.Step(t, "Feed two short speech bursts and the silence between them, then a full silence.")
	for _, chunk := range chunks {
		ev, _ := st.Advance(chunk.speech, chunk.n, "", now)
		qt.True(t, "no SpeechStarted", !hear.QTAHasKind(ev, application.SpeechStarted))
	}

	qt.Step(t, "Feed a real onset with \"hello\".")
	ev, done := st.Advance(true, hear.QTAOnsetSamples(), "hello", now)
	qt.True(t, "SpeechStarted and SpeechPartial \"hello\"", !done && len(ev) == 2 &&
		ev[0].Kind == application.SpeechStarted &&
		ev[1].Kind == application.SpeechPartial && ev[1].Text == "hello")
}
