package hearing

import (
	"testing"
	"time"

	"orb.local/core/application"
	hear "orb.local/orbd/infrastructure/hearing"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A finished turn stays quiet until the caller resets it.
// Goal: Speech after SpeechFinal is ignored, and the next utterance works after reset.
// Flow:
// 1. Finish "hello.". Expected: SpeechFinal.
// 2. Feed another onset and its silence. Expected: no events.
// 3. Reset the turn and finish "next.". Expected: SpeechStarted, SpeechPartial "next.", then SpeechFinal "next.".
// Value: One utterance cannot leak into the next.
func TestQuietAfterFinalUntilReset(t *testing.T) {
	catalog.Bind(t, "hearing.quiet-after-final")
	var st hear.QTATurn
	now := time.Unix(0, 0)

	qt.Step(t, "Finish \"hello.\".")
	st.Advance(true, hear.QTAOnsetSamples(), "hello.", now)
	ev, done := st.Advance(false, hear.QTASilenceSamples(), "hello.", now)
	qt.True(t, "SpeechFinal", done && hear.QTAHasKind(ev, application.SpeechFinal))

	qt.Step(t, "Feed another onset and its silence.")
	ev, done = st.Advance(true, hear.QTAOnsetSamples(), "next.", now.Add(time.Second))
	qt.True(t, "no events after the final", len(ev) == 0 && !done)
	ev, done = st.Advance(false, hear.QTASilenceSamples(), "next.", now.Add(2*time.Second))
	qt.True(t, "no events after the final", len(ev) == 0 && !done)

	qt.Step(t, "Reset the turn and finish \"next.\".")
	st.Reset()
	ev, done = st.Advance(true, hear.QTAOnsetSamples(), "next.", now.Add(3*time.Second))
	qt.True(t, "SpeechStarted, then SpeechPartial \"next.\"", !done && len(ev) == 2 &&
		ev[0].Kind == application.SpeechStarted &&
		ev[1].Kind == application.SpeechPartial && ev[1].Text == "next.")
	ev, done = st.Advance(false, hear.QTASilenceSamples(), "next.", now.Add(4*time.Second))
	qt.True(t, "SpeechFinal \"next.\"", done && hear.QTAHasKind(ev, application.SpeechFinal))
	for _, e := range ev {
		if e.Kind == application.SpeechFinal {
			qt.Equal(t, "SpeechFinal text", e.Text, "next.")
		}
	}
}
