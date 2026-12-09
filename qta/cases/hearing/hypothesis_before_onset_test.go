package hearing

import (
	"testing"
	"time"

	"orb.local/core/application"
	hear "orb.local/orbd/infrastructure/hearing"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: The recognizer can emit a hypothesis before enough voice has arrived.
// Goal: SpeechStarted and SpeechPartial wait until onset.
// Flow:
// 1. Feed speech just under onset with a hypothesis. Expected: no SpeechStarted and no SpeechPartial.
// 2. Feed the sample that crosses onset. Expected: SpeechStarted, then SpeechPartial with the hypothesis.
// Value: Early text does not open a turn.
func TestHypothesisBeforeOnset(t *testing.T) {
	catalog.Bind(t, "hearing.hypothesis-before-onset")
	var st hear.QTATurn
	now := time.Unix(0, 0)

	qt.Step(t, "Feed speech just under onset with a hypothesis.")
	ev, done := st.Advance(true, hear.QTAOnsetSamples()-1, "early text", now)
	qt.True(t, "no SpeechStarted and no SpeechPartial", !done &&
		!hear.QTAHasKind(ev, application.SpeechStarted) &&
		!hear.QTAHasKind(ev, application.SpeechPartial))

	qt.Step(t, "Feed the sample that crosses onset.")
	ev, done = st.Advance(true, 1, "early text", now)
	qt.True(t, "SpeechStarted, then SpeechPartial with the hypothesis", !done && len(ev) == 2 &&
		ev[0].Kind == application.SpeechStarted &&
		ev[1].Kind == application.SpeechPartial && ev[1].Text == "early text")
}
