package contextindex

import (
	"strings"
	"unicode"
)

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// Terms splits mixed Chinese and English text into unicode61-friendly tokens.
// Latin words stay whole. A CJK run becomes overlapping bigrams so a
// two-character word such as "竞态" matches inside a longer phrase.
func Terms(text string) []string {
	var terms []string
	seen := make(map[string]bool)
	add := func(term string) {
		if term == "" || seen[term] {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	var cjk []rune
	var latin []rune
	flushCJK := func() {
		switch len(cjk) {
		case 0:
		case 1:
			add(string(cjk))
		default:
			for i := 0; i+1 < len(cjk); i++ {
				add(string(cjk[i : i+2]))
			}
		}
		cjk = nil
	}
	flushLatin := func() {
		if len(latin) == 0 {
			return
		}
		add(strings.ToLower(string(latin)))
		latin = nil
	}
	for _, r := range text {
		switch {
		case isCJK(r):
			flushLatin()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			flushCJK()
			latin = append(latin, r)
		default:
			flushCJK()
			flushLatin()
		}
	}
	flushCJK()
	flushLatin()
	return terms
}

// MatchQuery builds an FTS5 MATCH expression. It returns an empty string when
// text has no searchable term. CJK runs contribute bigrams rather than the
// whole run, because unicode61 keeps a contiguous CJK phrase as one token.
func MatchQuery(text string) string {
	terms := Terms(text)
	if len(terms) == 0 {
		return ""
	}
	parts := make([]string, len(terms))
	for i, term := range terms {
		parts[i] = `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
	}
	return strings.Join(parts, " AND ")
}

// CJKBigrams returns the CJK tokens from Terms, separated by spaces, for the
// FTS5 cjk column.
func CJKBigrams(text string) string {
	var b strings.Builder
	for _, term := range Terms(text) {
		if !containsCJK(term) {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(term)
	}
	return b.String()
}

func containsCJK(text string) bool {
	for _, r := range text {
		if isCJK(r) {
			return true
		}
	}
	return false
}

// Excerpt returns a short window of text around the earliest query term.
func Excerpt(text, query string, radius int) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if radius < 1 {
		radius = 80
	}
	runes := []rune(text)
	// Spend the existing excerpt budget on evidence. A subject near the
	// start of a short turn should not clip the value at its other end.
	if len(runes) <= 2*radius {
		return text
	}
	lower := []rune(strings.ToLower(text))
	best := 0
	found := false
	for _, term := range Terms(query) {
		at := indexRunes(lower, []rune(term))
		if at >= 0 && (!found || at < best) {
			best = at
			found = true
		}
	}
	if !found {
		return clipRunes(runes, radius*2)
	}
	start := min(max(0, best-radius), len(runes)-2*radius)
	end := start + 2*radius
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

func indexRunes(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

func clipRunes(runes []rune, n int) string {
	if len(runes) <= n {
		return string(runes)
	}
	return string(runes[:n]) + "…"
}
