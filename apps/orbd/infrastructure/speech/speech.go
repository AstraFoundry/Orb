// Package speech implements application.Speech.
//
// English and Chinese both use sherpa-onnx's Kokoro int8 multi-lang v1.1
// pack (model, voices, us-en and zh lexicons, zh phone/date/number FSTs).
// That is the Kokoro build sherpa's OfflineTts can load. The kokoro-onnx
// files kokoro-v1.0.int8.onnx and voices-v1.0.bin have no tokens or lexicon,
// so they are not used here.
//
// The v1.1 pack has no af_sarah. English is spoken with af_maple (speaker 0),
// the American female voice in the pack; a request for af_sarah maps to it.
// The research round-trip of this pack was intelligible in English. Chinese
// uses zf_001 (speaker 3).
//
// OfflineTts returns a whole utterance, and the callback type on
// GenerateWithCallback is not exported, so a call cannot stream from inside
// the synthesizer. Speak still sends ~100 ms slices and checks cancellation
// between them, which lets playback start on the first slice.
package speech

import (
	"context"
	"strconv"
	"strings"
	"unicode"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/audio"
)

const (
	// playbackRate matches audio.PlaybackRate.
	playbackRate = audio.PlaybackRate
	chunkSamples = playbackRate / 10 // 100 ms
)

// DetectLanguage returns Chinese when the text contains Han characters.
func DetectLanguage(text string, hint application.Language) application.Language {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return application.SimplifiedChinese
		}
	}
	if hint == application.SimplifiedChinese || hint == application.English {
		return hint
	}
	return application.English
}

// speakerID maps a voice name onto the multi-lang v1.1 pack.
// af_sarah is not in the pack; it uses af_maple (0) for English.
func speakerID(voice string, lang application.Language) int {
	v := strings.ToLower(strings.TrimSpace(voice))
	switch v {
	case "af_sol":
		return 1
	case "bf_vale":
		return 2
	case "zf_001":
		return 3
	case "af_maple":
		return 0
	case "", "af_sarah", "default":
		if lang == application.SimplifiedChinese {
			return 3
		}
		return 0
	default:
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < 103 {
			return n
		}
		if lang == application.SimplifiedChinese {
			return 3
		}
		return 0
	}
}

func emitChunks(ctx context.Context, samples []float32, out chan<- []float32) {
	if chunkSamples <= 0 {
		return
	}
	for i := 0; i < len(samples); {
		if err := ctx.Err(); err != nil {
			return
		}
		j := i + chunkSamples
		if j > len(samples) {
			j = len(samples)
		}
		chunk := make([]float32, j-i)
		copy(chunk, samples[i:j])
		select {
		case <-ctx.Done():
			return
		case out <- chunk:
		}
		i = j
	}
}
