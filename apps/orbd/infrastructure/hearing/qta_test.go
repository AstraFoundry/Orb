package hearing

import (
	"testing"
	"time"

	"orb.local/core/application"
)

func TestQTAChineseSentenceEnders(t *testing.T) {
	now := time.Unix(0, 0)
	for _, ender := range []string{"。", "？", "！"} {
		t.Run(ender, func(t *testing.T) {
			text := "好" + ender
			var st turnState
			st.advance(true, onsetSamples, text, now)
			ev, done := st.advance(false, silenceSamples-1, text, now)
			if done || hasKind(ev, application.SpeechFinal) {
				t.Fatalf("%s ended before 500 ms: %#v done=%v", ender, ev, done)
			}
			ev, done = st.advance(false, 1, text, now)
			if !done || !hasKind(ev, application.SpeechFinal) {
				t.Fatalf("%s should end at 500 ms, got %#v done=%v", ender, ev, done)
			}
			want := now.Add(-time.Duration(silenceSamples) * time.Second / turnRate)
			for _, e := range ev {
				if e.Kind == application.SpeechFinal && !e.At.Equal(want) {
					t.Fatalf("%s speech end %s, want %s", ender, e.At, want)
				}
			}
		})
	}
}

func TestQTAHypothesisBeforeOnset(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	ev, done := st.advance(true, onsetSamples-1, "early text", now)
	if done || hasKind(ev, application.SpeechStarted) || hasKind(ev, application.SpeechPartial) {
		t.Fatalf("hypothesis before onset emitted %#v done=%v", ev, done)
	}
	ev, done = st.advance(true, 1, "early text", now)
	if done || len(ev) != 2 ||
		ev[0].Kind != application.SpeechStarted ||
		ev[1].Kind != application.SpeechPartial || ev[1].Text != "early text" {
		t.Fatalf("crossing onset = %#v done=%v", ev, done)
	}
}

func TestQTAQuietAfterFinalUntilReset(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	st.advance(true, onsetSamples, "hello.", now)
	ev, done := st.advance(false, silenceSamples, "hello.", now)
	if !done || !hasKind(ev, application.SpeechFinal) {
		t.Fatalf("final = %#v done=%v", ev, done)
	}

	ev, done = st.advance(true, onsetSamples, "next.", now.Add(time.Second))
	if len(ev) != 0 || done {
		t.Fatalf("after final, got %#v done=%v", ev, done)
	}
	ev, done = st.advance(false, silenceSamples, "next.", now.Add(2*time.Second))
	if len(ev) != 0 || done {
		t.Fatalf("after final silence, got %#v done=%v", ev, done)
	}

	st = turnState{}
	ev, done = st.advance(true, onsetSamples, "next.", now.Add(3*time.Second))
	if done || len(ev) != 2 ||
		ev[0].Kind != application.SpeechStarted ||
		ev[1].Kind != application.SpeechPartial || ev[1].Text != "next." {
		t.Fatalf("next utterance = %#v done=%v", ev, done)
	}
	ev, done = st.advance(false, silenceSamples, "next.", now.Add(4*time.Second))
	if !done || !hasKind(ev, application.SpeechFinal) {
		t.Fatalf("next final = %#v done=%v", ev, done)
	}
	for _, e := range ev {
		if e.Kind == application.SpeechFinal && e.Text != "next." {
			t.Fatalf("next final text %q", e.Text)
		}
	}
}

func TestQTAChatterBelowOnsetThenRealStart(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	// VAD can flag background noise as speech. These bursts, and the silence
	// between them, stay under onset. The trailing silence is long enough to
	// close that noise run.
	chunks := []struct {
		speech bool
		n      int
	}{
		{true, turnRate * 50 / 1000},
		{false, turnRate * 200 / 1000},
		{true, turnRate * 40 / 1000},
		{false, silenceSamples},
	}
	for i, chunk := range chunks {
		ev, _ := st.advance(chunk.speech, chunk.n, "", now)
		if hasKind(ev, application.SpeechStarted) {
			t.Fatalf("chatter chunk %d emitted SpeechStarted: %#v", i, ev)
		}
	}

	ev, done := st.advance(true, onsetSamples, "hello", now)
	if done || len(ev) != 2 ||
		ev[0].Kind != application.SpeechStarted ||
		ev[1].Kind != application.SpeechPartial || ev[1].Text != "hello" {
		t.Fatalf("onset after chatter = %#v done=%v state=%+v", ev, done, st)
	}
}
