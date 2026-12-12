package hearing

import "math"

// foreground tracks levels only for the lifetime of a microphone stream.
// Unlike Personal VAD we have no enrolled speaker. Relative level is a weak
// proximity cue, so cap its influence and relax it during pauses.
type foreground struct {
	noise, voice float64
}

func (f *foreground) accept(pcm []float32, speech, started bool) bool {
	if len(pcm) == 0 {
		return false
	}
	var power float64
	for _, v := range pcm {
		power += float64(v) * float64(v)
	}
	level := math.Sqrt(power / float64(len(pcm)))
	seconds := float64(len(pcm)) / sampleRate
	if !speech {
		// Avoid learning a loud transient or the leading edge of a word
		// while Silero is still deciding. Follow falling noise faster.
		tau := 1.5
		if level < f.noise {
			tau = 0.25
		}
		f.noise += (min(level, 0.02) - f.noise) * (-math.Expm1(-seconds / tau))
	}
	if !started {
		f.voice *= math.Exp(-seconds / 12)
	}
	if !speech {
		return false
	}
	// About 6 dB above ambient and within 16 dB of recent speech.
	// Once admitted, keep softer syllables through the end of the turn.
	threshold := max(0.001, min(0.008, 2*f.noise), f.voice*0.16)
	if started {
		threshold *= 0.5
	}
	if level < threshold {
		return false
	}
	if started {
		f.voice += (min(level, 0.05) - f.voice) * (-math.Expm1(-seconds / 0.35))
	}
	return true
}
