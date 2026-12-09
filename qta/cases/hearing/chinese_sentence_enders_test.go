package hearing

import (
	"testing"
	"time"

	"orb.local/core/application"
	hear "orb.local/orbd/infrastructure/hearing"
	"orb.local/qta/catalog"
	"orb.local/qta/qt"
)

// Scene: A Chinese sentence can end with 。, ？, or ！.
// Goal: The turn waits 500 ms of silence, then stamps SpeechFinal at the end of the speech.
// Flow:
// 1. Feed the onset and the sentence.
// 2. Feed silence just under 500 ms. Expected: no SpeechFinal.
// 3. Feed the rest of the 500 ms. Expected: SpeechFinal.At is the speech end.
// Value: A pause shorter than 500 ms does not cut the user off.
func TestChineseSentenceEnders(t *testing.T) {
	now := time.Unix(0, 0)
	for _, ender := range []string{"。", "？", "！"} {
		t.Run(ender, func(t *testing.T) {
			catalog.Bind(t, "hearing.chinese-sentence-enders")
			text := "好" + ender
			var st hear.QTATurn

			qt.Step(t, "Feed the onset and the sentence.")
			st.Advance(true, hear.QTAOnsetSamples(), text, now)

			qt.Step(t, "Feed silence just under 500 ms.")
			ev, done := st.Advance(false, hear.QTASilenceSamples()-1, text, now)
			qt.True(t, "no SpeechFinal", !done && !hear.QTAHasKind(ev, application.SpeechFinal))

			qt.Step(t, "Feed the rest of the 500 ms.")
			ev, done = st.Advance(false, 1, text, now)
			qt.True(t, "SpeechFinal", done && hear.QTAHasKind(ev, application.SpeechFinal))
			want := now.Add(-time.Duration(hear.QTASilenceSamples()) * time.Second / time.Duration(hear.QTATurnRate()))
			for _, e := range ev {
				if e.Kind == application.SpeechFinal {
					qt.Equal(t, "SpeechFinal.At is the speech end", e.At, want)
				}
			}
		})
	}
}
