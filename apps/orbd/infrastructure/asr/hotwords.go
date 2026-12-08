package asr

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"orb.local/core/domain"
)

const (
	maxHotwords     = 30
	maxHotwordRunes = 64
	maxContextRunes = 2048
)

// Hotwords is the recognition prompt: enabled agents' product names, then
// Orb, agent, Feed, and the Main Agent model name. At most 30 terms. The
// spellings are joined with spaces when they are sent.
func Hotwords(agents []domain.Agent, model string) []string {
	var out []string
	seen := map[string]struct{}{}
	add := func(term string) {
		if len(out) >= maxHotwords {
			return
		}
		term = canonical(term)
		if term == "" {
			return
		}
		if _, ok := seen[term]; ok {
			return
		}
		seen[term] = struct{}{}
		out = append(out, term)
	}
	for _, agent := range agents {
		if agent.Enabled {
			add(agent.Name)
		}
	}
	add("Orb")
	add("agent")
	add("Feed")
	add(model)
	return out
}

// Context joins canonical spellings with spaces. An empty list is an empty
// prompt, so a resident worker does not keep the previous request's terms.
func Context(hotwords []string) (string, error) {
	if len(hotwords) > maxHotwords {
		return "", errSentence("The speech recognizer was given too many words.")
	}
	for _, word := range hotwords {
		if canonical(word) != word {
			return "", errSentence("The speech recognizer was given a word it cannot use.")
		}
	}
	text := strings.Join(hotwords, " ")
	if utf8.RuneCountInString(text) > maxContextRunes {
		return "", errSentence("The speech recognizer was given too many words.")
	}
	return text, nil
}

func canonical(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || !utf8.ValidString(text) {
		return ""
	}
	if strings.Contains(text, "<|") || strings.Contains(text, "|>") {
		return ""
	}
	if utf8.RuneCountInString(text) > maxHotwordRunes {
		return ""
	}
	for _, r := range text {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ""
		}
	}
	return text
}
