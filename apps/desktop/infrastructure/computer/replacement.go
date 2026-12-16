package computer

import (
	"strings"

	"github.com/go-text/typesetting/segmenter"
	"orb.local/core/protocol"
)

// Some editors record a separate Undo for each word typed. Omit unchanged
// text only if the smaller selection is still unique and the complete
// document will agree with the reviewed result. Never widen the selection.
func narrowReplacement(field Item, p protocol.ComputerStep, result string) protocol.ComputerStep {
	before := field.Value
	start := strings.Index(before, p.Old)
	if start < 0 || p.Op != "replace" || !uniqueMatch(before, p.Old) ||
		result != strings.Replace(before, p.Old, p.Text, 1) {
		return p
	}
	a, b := boundaries(before), boundaries(result)
	// Test both sides with their surrounding document. A character may
	// combine with the preceding or following code point after editing.
	maxTrim := min(len(p.Old), len(p.Text)) - 1
	left, right := 0, 0
	for left < maxTrim && p.Old[left] == p.Text[left] {
		left++
	}
	for right < maxTrim && p.Old[len(p.Old)-right-1] == p.Text[len(p.Text)-right-1] {
		right++
	}

	// Retain enough surrounding text to disambiguate repeated values.
	// Both replacement arguments are bounded to 120 characters.
	for trim := min(maxTrim, left+right); trim > 0; trim-- {
		for l := min(trim, left); l >= max(0, trim-right); l-- {
			r := trim - l
			if !a[start+l] || !b[start+l] ||
				!a[start+len(p.Old)-r] || !b[start+len(p.Text)-r] {
				continue
			}
			old, text := p.Old[l:len(p.Old)-r], p.Text[l:len(p.Text)-r]
			if validText(old) && validText(text) && uniqueMatch(before, old) &&
				strings.Replace(before, old, text, 1) == result {
				p.Old, p.Text = old, text
				return p
			}
		}
	}
	return p
}

func boundaries(value string) map[int]bool {
	var seg segmenter.Segmenter
	if err := seg.InitWithString(value); err != nil {
		return nil
	}
	out := map[int]bool{0: true}
	iter := seg.GraphemeIterator()
	for iter.Next() {
		g := iter.Grapheme()
		out[g.OffsetInBytes+g.LengthInBytes] = true
	}
	return out
}
