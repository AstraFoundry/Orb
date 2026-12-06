package application

import (
	"strings"
	"unicode/utf8"
)

func oneLine(err error) string {
	if err == nil {
		return ""
	}
	s := strings.TrimSpace(strings.ReplaceAll(err.Error(), "\n", " "))
	if utf8.RuneCountInString(s) > 180 {
		s = string([]rune(s)[:180])
	}
	return s
}

func clipRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	if n <= 0 || utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func clipWords(s string, n int) string {
	s = strings.TrimSpace(s)
	fields := strings.Fields(s)
	if len(fields) <= n {
		return clipRunes(s, 80)
	}
	return strings.Join(fields[:n], " ")
}

func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for i, r := range s {
		switch r {
		case '.', '!', '?', '。', '！', '？':
			return strings.TrimSpace(s[:i+utf8.RuneLen(r)])
		}
	}
	return clipWords(s, 12)
}

func titleFromPrompt(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return clipRunes(s, 80)
}

// backchannel reports whether a partial is only a short acknowledgement.
// Empty text is not a backchannel.
func backchannel(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, " \t\r\n.,!?;:。！？，、~…\"'")
	if s == "" {
		return false
	}
	if backWords[s] {
		return true
	}
	s = strings.ReplaceAll(s, "-", " ")
	parts := strings.Fields(s)
	if len(parts) == 0 || len(parts) > 3 {
		return false
	}
	for _, p := range parts {
		if !backWords[p] {
			return false
		}
	}
	return true
}

var backWords = map[string]bool{
	"嗯": true, "啊": true, "对": true,
	"mm": true, "mmm": true, "mhm": true,
	"uh": true, "huh": true, "uhhuh": true,
	"ok": true, "okay": true,
}

func mergeTranscript(prev, next string) string {
	prev = strings.TrimSpace(prev)
	next = strings.TrimSpace(next)
	if next == "" {
		return prev
	}
	if prev == "" || strings.HasPrefix(next, prev) || strings.Contains(next, prev) {
		return next
	}
	// Chinese has no word space; keep a space only between Latin words.
	if lastRuneLatin(prev) && firstRuneLatin(next) {
		return prev + " " + next
	}
	return prev + next
}

func lastRuneLatin(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func firstRuneLatin(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}
