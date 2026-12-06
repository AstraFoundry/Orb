package application

import (
	"strings"
	"unicode/utf8"
)

// clauseRunes is where a streamed reply is spoken even without punctuation.
const clauseRunes = 60

// clauseBreaks are the marks that end a speakable clause. The ASCII comma is
// not one of them; the ideographic comma is.
var clauseBreaks = map[rune]bool{
	'。': true, '！': true, '？': true,
	'.': true, '!': true, '?': true,
	'，': true, ';': true, '\n': true,
}

// clauseSplitter cuts streamed text into clauses Orb can speak.
type clauseSplitter struct {
	buf string
}

// Push appends streamed text and returns every clause that is now complete.
func (s *clauseSplitter) Push(delta string) []string {
	if delta == "" {
		return nil
	}
	s.buf += delta
	var out []string
	for {
		cut, ok := clauseCut(s.buf)
		if !ok {
			return out
		}
		out = append(out, s.buf[:cut])
		s.buf = s.buf[cut:]
	}
}

// Flush returns any unfinished tail, including a short final clause.
func (s *clauseSplitter) Flush() string {
	tail := s.buf
	s.buf = ""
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

// clauseCut returns the byte length of the first complete clause.
func clauseCut(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	runes := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if isClauseBreak(s, i, r) {
			return i + size, true
		}
		i += size
		runes++
		if runes >= clauseRunes {
			return i, true
		}
	}
	return 0, false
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

// speakable reports whether a clause contains anything to synthesize.
func speakable(s string) bool {
	return strings.TrimSpace(s) != ""
}
