// Package search finds posts, goals and decisions in the Feed and the
// Goals by words and facets (ADR 023): free words match anywhere in an
// item's text; project:, tag:, is: and kind: narrow by what Orb knows of
// it. Quoted phrases keep their spaces.
package search

import (
	"strings"
	"unicode"
)

// Query is a parsed search.
type Query struct {
	Words    []string
	Projects []string
	Tags     []string
	Is       []string
	Kinds    []string
}

// Empty reports whether the query asks for nothing.
func (q Query) Empty() bool {
	return len(q.Words)+len(q.Projects)+len(q.Tags)+len(q.Is)+len(q.Kinds) == 0
}

// Fold is the comparison form of text: lower case, whitespace collapsed.
func Fold(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Parse reads a query such as `project:orb is:blocked "upload race" retry`.
// An unknown key stays a word, so "http://x" or "12:30" still search.
func Parse(text string) Query {
	var q Query
	for _, tok := range tokens(text) {
		key, value, ok := strings.Cut(tok, ":")
		value = Fold(strings.Trim(value, `"`))
		if ok && value != "" {
			switch strings.ToLower(key) {
			case "project", "p":
				q.Projects = append(q.Projects, value)
				continue
			case "tag", "t":
				q.Tags = append(q.Tags, value)
				continue
			case "is", "status":
				q.Is = append(q.Is, value)
				continue
			case "kind", "type":
				q.Kinds = append(q.Kinds, value)
				continue
			}
		}
		if w := Fold(strings.Trim(tok, `"`)); w != "" {
			q.Words = append(q.Words, w)
		}
	}
	return q
}

// tokens splits on spaces outside double quotes.
func tokens(text string) []string {
	var out []string
	var b strings.Builder
	quoted := false
	for _, r := range text {
		switch {
		case r == '"':
			quoted = !quoted
			b.WriteRune(r)
		case unicode.IsSpace(r) && !quoted:
			if b.Len() > 0 {
				out = append(out, b.String())
				b.Reset()
			}
		default:
			b.WriteRune(r)
		}
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

// Item is what search knows of one post, goal or decision.
type Item struct {
	Key     string
	Text    string // every searchable word of it
	Project string
	Tags    []string
	// States are the is: words it answers to (blocked, needs-you, running,
	// done, failed, archived, pinned, muted, decision…).
	States []string
	Kind   string
}

// Match reports whether the item answers every part of the query.
func (q Query) Match(it Item) bool {
	text := Fold(it.Text + " " + it.Project + " " + strings.Join(it.Tags, " "))
	for _, w := range q.Words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	project := Fold(it.Project)
	for _, p := range q.Projects {
		if !strings.Contains(project, p) {
			return false
		}
	}
	for _, t := range q.Tags {
		if !anyFold(it.Tags, func(x string) bool { return x == t || strings.HasSuffix(x, ":"+t) || strings.HasPrefix(x, t+":") }) {
			return false
		}
	}
	for _, s := range q.Is {
		if !anyFold(it.States, func(x string) bool { return x == s }) {
			return false
		}
	}
	for _, k := range q.Kinds {
		if Fold(it.Kind) != k {
			return false
		}
	}
	return true
}

func anyFold(list []string, fn func(string) bool) bool {
	for _, x := range list {
		if fn(Fold(x)) {
			return true
		}
	}
	return false
}

// Filter returns the keys of the items the query matches, in order.
func Filter(text string, items []Item) []string {
	q := Parse(text)
	out := []string{}
	for _, it := range items {
		if q.Empty() || q.Match(it) {
			out = append(out, it.Key)
		}
	}
	return out
}
