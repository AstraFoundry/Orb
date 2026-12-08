package asr

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SpeechFloor is -42 dBFS RMS. Quiet windows and the hotword gate share it.
const SpeechFloor = 0.008

// Classify reports whether any 20 ms span reaches the speech floor.
// A shorter buffer is one span. Non-finite samples are invalid, not silence.
func Classify(samples []float32) (speech, invalid bool) {
	const window = 16000 / 50
	if len(samples) == 0 {
		return false, false
	}
	step := window
	if len(samples) < step {
		step = len(samples)
	}
	for start := 0; start < len(samples); start += step {
		end := start + step
		if end > len(samples) {
			end = len(samples)
		}
		var energy float64
		for _, sample := range samples[start:end] {
			if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
				return false, true
			}
			energy += float64(sample) * float64(sample)
		}
		if math.Sqrt(energy/float64(end-start)) >= SpeechFloor {
			speech = true
		}
	}
	return speech, false
}

// SplitAtQuiet cuts audio into pieces no longer than limit seconds, choosing
// the lowest-energy 20 ms window in the last third of each span.
func SplitAtQuiet(samples []float32, rate, limit int) [][]float32 {
	if rate <= 0 || limit <= 0 || len(samples) == 0 {
		if len(samples) == 0 {
			return nil
		}
		return [][]float32{samples}
	}
	window := rate / 50
	if window < 1 {
		window = 1
	}
	max := rate * limit
	var out [][]float32
	for len(samples) > max {
		best, bestEnergy := max, float32(-1)
		for start := max * 2 / 3; start+window <= max; start += window {
			var energy float32
			for _, s := range samples[start : start+window] {
				energy += s * s
			}
			if bestEnergy < 0 || energy < bestEnergy {
				best, bestEnergy = start+window/2, energy
			}
		}
		if best <= 0 || best >= len(samples) {
			best = max
		}
		out = append(out, samples[:best])
		samples = samples[best:]
	}
	if len(samples) > 0 {
		out = append(out, samples)
	}
	return out
}

// JoinText concatenates recognition pieces, inserting a space only between
// Latin letters or digits.
func JoinText(parts ...string) string {
	var b strings.Builder
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if b.Len() > 0 {
			last, _ := utf8.DecodeLastRuneInString(b.String())
			first, _ := utf8.DecodeRuneInString(part)
			if !isCJK(last) && !isCJK(first) && !unicode.IsSpace(last) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(part)
	}
	return b.String()
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}
