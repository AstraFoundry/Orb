package computer

import (
	"image"
	"strings"
	"unicode/utf8"
)

func validCaption(s string) bool {
	return utf8.ValidString(s) && validText(s) && utf8.RuneCountInString(s) <= 72 &&
		len(strings.Fields(s)) <= 6 && strings.TrimSpace(s) == s
}

// An annotation can follow a short, exact run of words on one line.
// Count weak duplicates too. Never join across columns, lines or controls
// based on text alone. These boxes have no input authority.
func matchCaption(w Window, size image.Point, words []cellWord, caption string) (Item, bool) {
	if !validCaption(caption) || len(words) > 512 || w.NoPreview {
		return Item{}, false
	}
	want := strings.Fields(caption)
	var hit image.Rectangle
	for start := 0; start+len(want) <= len(words); start++ {
		run := words[start : start+len(want)]
		var line, previous image.Rectangle
		for i, token := range want {
			word := run[i]
			if word.Text != token {
				break
			}
			box := word.bounds(w, size)
			if box.Dx() < 2 || box.Dy() < 4 {
				return Item{}, false
			}
			if i > 0 {
				overlap := min(previous.Max.Y, box.Max.Y) - max(previous.Min.Y, box.Min.Y)
				gap := box.Min.X - previous.Max.X
				if overlap*2 < max(previous.Dy(), box.Dy()) || gap < -1 || gap > max(previous.Dy(), box.Dy()) {
					break
				}
			}
			line, previous = line.Union(box), box
			if i == len(want)-1 {
				if !hit.Empty() {
					return Item{}, false
				}
				for _, part := range run {
					if !(part.Confidence >= .75 && part.Confidence <= 1) {
						return Item{}, false
					}
				}
				hit = line
			}
		}
	}
	if hit.Empty() {
		return Item{}, false
	}
	return Item{ID: 1, Role: "static", Label: caption, X: hit.Min.X, Y: hit.Min.Y, W: hit.Dx(), H: hit.Dy()}, true
}
