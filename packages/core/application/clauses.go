package application

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// clauseRunes is where a streamed reply is spoken even without punctuation.
const clauseRunes = 60

// firstClauseRunes caps the first clause of a reply so synthesis can start
// before a whole sentence is ready.
const firstClauseRunes = 24

// clauseBreaks are the marks that end a speakable clause. The ASCII comma is
// not one of them after the first clause; the ideographic comma is.
var clauseBreaks = map[rune]bool{
	'。': true, '！': true, '？': true,
	'.': true, '!': true, '?': true,
	'，': true, ';': true, '\n': true,
}

// clauseSplitter cuts streamed text into clauses Orb can speak.
// The first clause also breaks at an ASCII comma or at firstClauseRunes.
type clauseSplitter struct {
	buf   string
	begun bool
}

// Push appends streamed text and returns every clause that is now complete.
func (s *clauseSplitter) Push(delta string) []string {
	if delta == "" {
		return nil
	}
	s.buf += delta
	var out []string
	for {
		cut, ok := clauseCut(s.buf, !s.begun)
		if !ok {
			return out
		}
		out = append(out, s.buf[:cut])
		s.buf = s.buf[cut:]
		s.begun = true
	}
}

// Flush returns any unfinished tail, including a short final clause.
func (s *clauseSplitter) Flush() string {
	tail := s.buf
	s.buf = ""
	if tail != "" {
		s.begun = true
	}
	return tail
}

// SplitClauses splits a finished string the way the voice loop would.
func SplitClauses(s string) []string {
	sp := clauseSplitter{}
	out := sp.Push(s)
	if tail := sp.Flush(); tail != "" {
		out = append(out, tail)
	}
	return out
}

// clauseSlack is how far a cut may run past the rune cap to finish a path,
// URL, or code span, so a file name is spoken whole.
const clauseSlack = 48

// clauseCut returns the byte length of the first complete clause.
// first uses the short opening rule: an ASCII comma, or firstClauseRunes.
func clauseCut(s string, first bool) (int, bool) {
	if s == "" {
		return 0, false
	}
	limit := clauseRunes
	if first {
		limit = firstClauseRunes
	}
	runes := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if clauseMark(s, i, r, first) {
			return i + size, true
		}
		i += size
		runes++
		if runes >= limit && !spanOpen(s, i) {
			return i, true
		}
		if runes >= limit+clauseSlack {
			return i, true
		}
	}
	return 0, false
}

// clauseMark reports a speakable boundary. Dots inside paths, URLs, and
// code spans are not sentence ends, and a decimal point is not one either.
func clauseMark(s string, i int, r rune, first bool) bool {
	comma := first && r == ',' && !commaInNumber(s, i)
	if !comma && !isClauseBreak(s, i, r) {
		return false
	}
	if insideBackticks(s, i) || tokenKind(s, i) == tokURL {
		return false
	}
	if r == '.' && tokenKind(s, i) == tokPath && !sentenceDot(s, i) {
		return false
	}
	return true
}

func commaInNumber(s string, i int) bool {
	if i == 0 || i+1 >= len(s) {
		return false
	}
	prev, _ := utf8.DecodeLastRuneInString(s[:i])
	next, size := utf8.DecodeRuneInString(s[i+1:])
	if size == 0 {
		return false
	}
	return prev >= '0' && prev <= '9' && next >= '0' && next <= '9'
}

func isClauseBreak(s string, i int, r rune) bool {
	if !clauseBreaks[r] {
		return false
	}
	if r != '.' {
		return true
	}
	// Keep decimals such as "1.2" in one clause.
	if i == 0 {
		return true
	}
	prev, _ := utf8.DecodeLastRuneInString(s[:i])
	next, size := utf8.DecodeRuneInString(s[i+1:])
	if size == 0 {
		return true
	}
	return prev < '0' || prev > '9' || next < '0' || next > '9'
}

// sentenceDot is a period that ends a sentence, including one glued to a
// file name ("notes.txt."). A period before an extension ("notes.txt") is not.
func sentenceDot(s string, i int) bool {
	if i+1 >= len(s) {
		return true
	}
	next, _ := utf8.DecodeRuneInString(s[i+1:])
	if unicode.IsSpace(next) {
		return true
	}
	switch next {
	case '`', '"', '\'', ')', ']', '}', '>', ',', ';', ':', '!', '?':
		return true
	default:
		return false
	}
}

func insideBackticks(s string, i int) bool {
	n := 0
	for j := 0; j < i && j < len(s); {
		r, size := utf8.DecodeRuneInString(s[j:])
		if r == '`' {
			n++
		}
		j += size
	}
	return n%2 == 1
}

type tokenClass int

const (
	tokPlain tokenClass = iota
	tokPath
	tokURL
)

func tokenKind(s string, i int) tokenClass {
	tok := tokenAround(s, i)
	if strings.Contains(tok, "://") {
		return tokURL
	}
	if strings.ContainsAny(tok, `/\`) {
		return tokPath
	}
	return tokPlain
}

// spanOpen reports that a cut at byte i would land inside a path, URL, or
// code span. The rune cap waits for that span to end.
func spanOpen(s string, i int) bool {
	if i <= 0 || i >= len(s) {
		return false
	}
	if insideBackticks(s, i) {
		return true
	}
	prev, _ := utf8.DecodeLastRuneInString(s[:i])
	next, _ := utf8.DecodeRuneInString(s[i:])
	if unicode.IsSpace(prev) || unicode.IsSpace(next) {
		return false
	}
	return tokenKind(s, i) != tokPlain
}

func tokenAround(s string, i int) string {
	if i < 0 {
		i = 0
	}
	if i > len(s) {
		i = len(s)
	}
	start := i
	if start >= len(s) && start > 0 {
		start--
	}
	for start > 0 {
		r, size := utf8.DecodeLastRuneInString(s[:start])
		if unicode.IsSpace(r) {
			break
		}
		start -= size
	}
	end := start
	for end < len(s) {
		r, size := utf8.DecodeRuneInString(s[end:])
		if unicode.IsSpace(r) {
			break
		}
		end += size
	}
	return s[start:end]
}

// speakable reports whether a clause contains anything to synthesize.
func speakable(s string) bool {
	return strings.TrimSpace(s) != ""
}
