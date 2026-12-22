package hearing

import (
	"testing"
	"time"

	"orb.local/core/application"
)

func TestTurnOnsetPartialAndFinal(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	// 100 ms is under the 120 ms onset.
	ev, done := st.advance(true, turnRate*100/1000, "hi", now)
	if len(ev) != 0 || done {
		t.Fatalf("early speech emitted %#v done=%v", ev, done)
	}
	ev, done = st.advance(true, turnRate*40/1000, "hi", now)
	if done || len(ev) != 2 || ev[0].Kind != application.SpeechStarted || ev[1].Kind != application.SpeechPartial || ev[1].Text != "hi" {
		t.Fatalf("onset = %#v", ev)
	}
	ev, done = st.advance(true, turnRate*20/1000, "hi", now)
	if len(ev) != 0 || done {
		t.Fatalf("unchanged hypothesis emitted %#v", ev)
	}
	ev, _ = st.advance(true, turnRate*20/1000, "hi there", now)
	if len(ev) != 1 || ev[0].Kind != application.SpeechPartial || ev[0].Text != "hi there" {
		t.Fatalf("partial = %#v", ev)
	}

	// "hi there" is short and has no sentence punctuation, so the turn waits 900 ms.
	ev, done = st.advance(false, extendedSilenceSamples-turnRate*20/1000, "hi there", now)
	if done || hasKind(ev, application.SpeechFinal) {
		t.Fatalf("ended before 900 ms: %#v", ev)
	}
	ev, done = st.advance(false, turnRate*20/1000, "hi there", now)
	if !done || !hasKind(ev, application.SpeechFinal) {
		t.Fatalf("want final at 900 ms, got %#v done=%v", ev, done)
	}
}

func TestTurnPunctuationEndsSooner(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	st.advance(true, onsetSamples, "hello.", now)
	ev, done := st.advance(false, silenceSamples, "hello.", now)
	if !done || !hasKind(ev, application.SpeechFinal) {
		t.Fatalf("punctuated short text should end at 500 ms, got %#v", ev)
	}
	want := now.Add(-time.Duration(silenceSamples) * time.Second / turnRate)
	for _, e := range ev {
		if e.Kind == application.SpeechFinal && !e.At.Equal(want) {
			t.Fatalf("speech end %s, want %s", e.At, want)
		}
	}
}

func TestTurnLongTextDoesNotWait(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	text := "this is a longer phrase without punctuation"
	st.advance(true, onsetSamples, text, now)
	ev, done := st.advance(false, silenceSamples, text, now)
	if !done || !hasKind(ev, application.SpeechFinal) {
		t.Fatalf("long text should end at 500 ms, got %#v", ev)
	}
}

func TestTurnResumeCancelsThePause(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	st.advance(true, onsetSamples, "hello", now)
	ev, done := st.advance(false, extendedSilenceSamples-turnRate*50/1000, "hello", now)
	if done {
		t.Fatalf("paused too early: %#v", ev)
	}
	ev, done = st.advance(true, turnRate*40/1000, "hello there", now)
	if done || hasKind(ev, application.SpeechFinal) {
		t.Fatalf("speech should cancel the pause, got %#v", ev)
	}
	if st.silenceRun != 0 {
		t.Fatalf("silence run = %d", st.silenceRun)
	}
}

func TestTurnAbandonedAndBlip(t *testing.T) {
	var st turnState
	now := time.Unix(0, 0)
	st.advance(true, onsetSamples, "", now)
	ev, done := st.advance(false, silenceSamples, "", now)
	if !done || len(ev) != 1 || ev[0].Kind != application.SpeechAbandoned {
		t.Fatalf("want abandoned, got %#v", ev)
	}

	st = turnState{}
	st.advance(true, turnRate*40/1000, "", now)
	ev, done = st.advance(false, silenceSamples, "", now)
	if !done || len(ev) != 0 {
		t.Fatalf("a 40 ms blip should be dropped, got %#v done=%v", ev, done)
	}
	if st.heard != 0 {
		t.Fatalf("blip state was kept: %+v", st)
	}
}

func TestSeparatedTapsCannotAccumulateOnset(t *testing.T) {
	var st turnState
	for range 4 {
		for _, speech := range []bool{true, false} {
			ev, _ := st.advance(speech, turnRate/10, "", time.Now())
			if len(ev) != 0 {
				t.Fatalf("tap opened a turn: %v", ev)
			}
		}
	}
}

func TestContinuationCueSurvivesASRPunctuation(t *testing.T) {
	for _, text := range []string{"我想问那个。", "Please check the first report and.", "A complete statement.", "استمر؟", "इस वाक्य को पढ़ो।"} {
		var st turnState
		now := time.Now()
		st.advance(true, onsetSamples, text, now)
		if st.needSilence() != silenceSamples {
			t.Errorf("word ending changed the endpoint for %q", text)
		}
		st.advance(false, wordGapSamples+1, text, now)
		st.advance(true, onsetSamples, text, now)
		if _, done := st.advance(false, silenceSamples, text, now); done {
			t.Errorf("premature endpoint after hesitation for %q", text)
		}
		if ev, done := st.advance(false, extendedSilenceSamples-silenceSamples, text, now); !done || !hasKind(ev, application.SpeechFinal) {
			t.Errorf("missing resumed endpoint for %q", text)
		}
	}
}

func TestContinuationPunctuationAcrossLanguages(t *testing.T) {
	for _, text := range []string{"先看目标页，再看看下面的评论，", "Please check the first report…", "Please check the first report...", "Eine längere Pause —", "أخبرني عن هذا الأمر،"} {
		st := turnState{hypothesis: text}
		if st.needSilence() != extendedSilenceSamples {
			t.Errorf("premature endpoint for %q", text)
		}
	}
}

func TestResumedSpeechWithoutAPreviewKeepsNormalDecodeSlot(t *testing.T) {
	var st turnState
	now := time.Now()
	st.advance(true, onsetSamples, "", now)
	st.advance(false, wordGapSamples+1, "", now)
	st.advance(true, onsetSamples, "", now)
	if _, done := st.advance(false, silenceSamples, "", now); !done {
		t.Fatal("the recognizer did not get its ordinary decode window")
	}
}
