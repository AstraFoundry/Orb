package asr

import "strings"

// Transcript separates Qwen3's language envelope from the words.
// Plain text is accepted as-is.
func Transcript(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	metadata, body, tagged := strings.Cut(text, "<asr_text>")
	if !tagged {
		return text, nil
	}
	if metadata == "" {
		return strings.TrimSpace(body), nil
	}
	if !strings.HasPrefix(metadata, "language ") {
		return text, nil
	}
	if strings.TrimSpace(strings.TrimPrefix(metadata, "language ")) == "" {
		return "", errSentence("The speech recognizer returned an unreadable result.")
	}
	return strings.TrimSpace(body), nil
}

type errSentence string

func (e errSentence) Error() string { return string(e) }
