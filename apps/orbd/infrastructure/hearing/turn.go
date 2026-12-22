package hearing

import (
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"orb.local/core/application"
)

const (
	turnRate = 16000

	// SpeechStarted waits until this much voice activity has accumulated.
	onsetSamples = turnRate * 120 / 1000
	// A non-empty hypothesis ends the turn after this much trailing silence.
	silenceSamples = turnRate * 500 / 1000
	// Short text with no sentence punctuation waits longer, so a fragment can resume.
	extendedSilenceSamples = turnRate * 900 / 1000
	// Shorter than this, with no words, is dropped instead of announced.
	abandonMinSamples = turnRate * 60 / 1000
	shortRunes        = 12
	wordGapSamples    = turnRate * 160 / 1000
)

var (
	liveOnset    atomic.Int64
	liveSilence  atomic.Int64
	liveExtended atomic.Int64
)

func init() {
	liveOnset.Store(int64(onsetSamples))
	liveSilence.Store(int64(silenceSamples))
	liveExtended.Store(int64(extendedSilenceSamples))
}

func samplesFor(d time.Duration) int64 {
	n := int64(d) * turnRate / int64(time.Second)
	if n < 1 {
		n = 1
	}
	return n
}

// SetSpeechOnset is how much voice activity starts a turn. orbd applies
// orb.voice onset_ms here. The zero duration leaves the current value.
func SetSpeechOnset(d time.Duration) {
	if d <= 0 {
		return
	}
	liveOnset.Store(samplesFor(d))
}

// SetEndpointSilence is the trailing silence that ends a sentence.
// orbd applies orb.voice end_of_turn_ms here.
func SetEndpointSilence(d time.Duration) {
	if d <= 0 {
		return
	}
	liveSilence.Store(samplesFor(d))
}

// SetContinuationSilence is the longer pause after an unfinished clause.
// orbd applies orb.voice continuation_ms here.
func SetContinuationSilence(d time.Duration) {
	if d <= 0 {
		return
	}
	liveExtended.Store(samplesFor(d))
}

// turnState decides hearing events from VAD flags and the current hypothesis.
// It does not know about the recognizer. Reset it after finished comes back true.
type turnState struct {
	silenceRun   int
	heard        int
	betweenWords int
	resumed      bool
	started      bool
	ended        bool
	hypothesis   string
	partial      string
}

// advance consumes one chunk. speech is the VAD decision for that chunk,
// n is how many samples it contains, and text is the full hypothesis so far.
// finished means the utterance is over (final, abandoned, or a blip too
// small to report) and the recognizer should be reset.
func (st *turnState) advance(speech bool, n int, text string, now time.Time) (ev []application.HearingEvent, finished bool) {
	if st.ended || n <= 0 {
		return nil, false
	}
	text = strings.TrimSpace(text)
	if speech {
		// Bridge only brief gaps bounded by voice on both sides.
		// Never count trailing silence, pre-roll or ASR wait time.
		if st.started {
			if st.silenceRun <= wordGapSamples {
				st.betweenWords += st.silenceRun
			} else {
				st.resumed = true
			}
		}
		st.silenceRun = 0
		st.heard += n
		if !st.started && st.heard >= int(liveOnset.Load()) {
			st.started = true
			ev = append(ev, application.HearingEvent{Kind: application.SpeechStarted, At: now})
		}
	} else {
		st.silenceRun += n
		// Separated taps must not add up to an onset.
		if !st.started && st.heard > 0 && st.silenceRun >= turnRate*80/1000 {
			*st = turnState{}
			return nil, true
		}
	}
	if text != st.hypothesis {
		st.hypothesis = text
	}
	if st.started && st.hypothesis != "" && st.hypothesis != st.partial {
		st.partial = st.hypothesis
		ev = append(ev, application.HearingEvent{
			Kind: application.SpeechPartial,
			Text: st.hypothesis,
			At:   now,
		})
	}
	if speech || st.heard == 0 || st.silenceRun < st.needSilence() {
		return ev, false
	}
	switch {
	case st.hypothesis != "":
		// At is when speech ended, not when the silence rule fired.
		ago := time.Duration(st.silenceRun) * time.Second / turnRate
		ev = append(ev, application.HearingEvent{
			Kind: application.SpeechFinal,
			Text: st.hypothesis,
			At:   now.Add(-ago),
		})
	// Noise that never reached onset must not latch the turn. Abandon is
	// announced only after SpeechStarted; a shorter run is dropped so the
	// next real utterance can still start.
	case st.started && st.heard >= abandonMinSamples:
		ev = append(ev, application.HearingEvent{Kind: application.SpeechAbandoned, At: now})
	default:
		*st = turnState{}
		return ev, true
	}
	st.ended = true
	return ev, true
}

// Require at least 384 ms of actual activity spanning 576 ms. A
// short acknowledgement with a long trailing pause never qualifies.
func (st *turnState) sustained() bool {
	return st.started && st.heard >= turnRate*384/1000 && st.heard+st.betweenWords >= turnRate*576/1000
}

func (st *turnState) needSilence() int {
	// A recognizer without a draft still needs its normal decode slot.
	// Its endpoint remains cancellable when more speech arrives.
	if st.hypothesis != "" && (st.resumed || needsContinuation(st.hypothesis)) {
		n := int(liveExtended.Load())
		if n <= 0 {
			return extendedSilenceSamples
		}
		return n
	}
	n := int(liveSilence.Load())
	if n <= 0 {
		return silenceSamples
	}
	return n
}

// Follow acoustic pauses and Unicode punctuation. A recognizer can insert
// a sentence boundary even when the speaker has already paused and resumed.
func needsContinuation(s string) bool {
	last, _ := utf8.DecodeLastRuneInString(s)
	if strings.HasSuffix(s, "...") || last == '…' || unicode.Is(unicode.Dash, last) {
		return true
	}
	if unicode.Is(unicode.STerm, last) {
		return false
	}
	return unicode.Is(unicode.Terminal_Punctuation, last) || isShort(s)
}

func isShort(s string) bool {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n <= shortRunes
}
