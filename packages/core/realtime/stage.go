package realtime

import "strings"

const (
	stageMaxRunes     = 180
	stageMaxSentences = 2
)

// StageCaption keeps a home-stage line short. caption is what the stage
// shows. note is the full text when the reply is too long for the stage,
// and empty when caption is the whole reply.
func StageCaption(text string) (caption, note string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", ""
	}
	parts := splitSentences(text)
	if len(parts) <= stageMaxSentences && len([]rune(text)) <= stageMaxRunes {
		return text, ""
	}
	lead := strings.TrimSpace(parts[0])
	if runes := []rune(lead); len(runes) > stageMaxRunes {
		lead = strings.TrimSpace(string(runes[:stageMaxRunes]))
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
