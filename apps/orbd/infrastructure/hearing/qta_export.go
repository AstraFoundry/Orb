//go:build orbqta

package hearing

import (
	"time"

	"orb.local/core/application"
)

// QTATurn is the turn state the hearing cases drive. It adds no decisions.
type QTATurn struct{ st turnState }

// QTAOnsetSamples is the voice activity SpeechStarted waits for.
func QTAOnsetSamples() int {
	if n := int(liveOnset.Load()); n > 0 {
		return n
	}
	return onsetSamples
}

// QTASilenceSamples is the trailing silence that ends a sentence.
func QTASilenceSamples() int {
	if n := int(liveSilence.Load()); n > 0 {
		return n
	}
	return silenceSamples
}

// QTATurnRate is the sample rate turn timing is counted in.
func QTATurnRate() int { return turnRate }

// Advance consumes one chunk. The bool is finished, as advance reports it.
func (q *QTATurn) Advance(speech bool, n int, text string, now time.Time) ([]application.HearingEvent, bool) {
	return q.st.advance(speech, n, text, now)
}

// Reset clears the turn so the next utterance can start.
func (q *QTATurn) Reset() { q.st = turnState{} }

// QTAHasKind reports whether events contain kind.
func QTAHasKind(ev []application.HearingEvent, kind application.HearingEventKind) bool {
	return hasKind(ev, kind)
}

// QTACloudDecoder exposes the production utterance decoder without the
// platform's microphone and Silero dependency.
func QTACloudDecoder(target CloudTarget) decoder {
	return &cloudDecoder{target: target}
}
