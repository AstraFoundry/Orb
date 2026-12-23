package realtime

import (
	"strings"
	"sync/atomic"
)

const (
	stageMaxRunes     = 180
	stageMaxSentences = 2
)

var (
	liveStageSentences atomic.Int64
	liveStageRunes     atomic.Int64
)

func init() {
	liveStageSentences.Store(stageMaxSentences)
	liveStageRunes.Store(stageMaxRunes)
}

// SetStageLimits is how many sentences and runes the home stage keeps.
// Zero leaves that limit as it is. orbd applies orb.voice here.
func SetStageLimits(sentences, runes int) {
	if sentences > 0 {
		liveStageSentences.Store(int64(sentences))
	}
	if runes > 0 {
		liveStageRunes.Store(int64(runes))
	}
}

func stageLimits() (sentences, runes int) {
	sentences = int(liveStageSentences.Load())
	runes = int(liveStageRunes.Load())
	if sentences <= 0 {
		sentences = stageMaxSentences
	}
	if runes <= 0 {
		runes = stageMaxRunes
	}
	return sentences, runes
}

// StageLeadFits reports whether the spoken lead would survive projection
// as a complete sentence. Longer notes with a short lead are still valid.
func StageLeadFits(text string) bool {
	_, limit := stageLimits()
	parts := splitSentences(strings.TrimSpace(text))
	return len(parts) == 0 || len([]rune(parts[0])) <= limit
}

// StageCaption keeps a home-stage line short. caption is what the stage
// shows. note is the full text when the reply is too long for the stage,
// and empty when caption is the whole reply.
func StageCaption(text string) (caption, note string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", ""
	}
	maxSentences, maxRunes := stageLimits()
	parts := splitSentences(text)
	if len(parts) <= maxSentences && len([]rune(text)) <= maxRunes {
		return text, ""
	}
	lead := strings.TrimSpace(parts[0])
	if runes := []rune(lead); len(runes) > maxRunes {
		lead = strings.TrimSpace(string(runes[:maxRunes]))
	}
	if lead == "" || lead == text {
		return text, ""
	}
	return lead, text
}

func splitSentences(text string) []string {
	var parts []string
	var b strings.Builder
	rs := []rune(text)
	for i := 0; i < len(rs); i++ {
		b.WriteRune(rs[i])
		if sentenceEnd(rs, i) {
			if s := strings.TrimSpace(b.String()); s != "" {
				parts = append(parts, s)
			}
			b.Reset()
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		parts = append(parts, s)
	}
	if len(parts) == 0 {
		return []string{text}
	}
	return parts
}

func sentenceEnd(rs []rune, i int) bool {
	switch rs[i] {
	case '。', '！', '？':
		return true
	case '.', '!', '?':
		if i+1 >= len(rs) {
			return true
		}
		next := rs[i+1]
		return next == ' ' || next == '\n' || next == '\t'
	default:
		return false
	}
}
