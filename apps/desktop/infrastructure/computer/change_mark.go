package computer

import (
	"slices"
	"strings"
)

// A mark is scoped to one observed editor. Never store the title or the
// document name in a receipt. A zero mark means no evidence either way.
type editMark struct {
	native     bool
	x, y, w, h int
}

func documentMark(w Window) (editMark, bool) {
	if w.Dialog || w.NoPreview || w.ID == 0 {
		return editMark{}, false
	}
	if w.Edited != nil && w.Title != "" {
		return editMark{native: true}, *w.Edited
	}
	// A toolkit without AXEdited can expose a separate bullet immediately
	// to the left of the document caption. Require the same title anchor
	// above the editor on every read. Never search the body for punctuation.
	body := focusedField(w)
	if body.Role != "AXTextArea" || body.Y <= w.Y || w.Title != "" {
		return editMark{}, false
	}
	var title, dot Item
	for _, it := range w.Items {
		if it.Role != "label" || it.Y < w.Y || it.Y+it.H > body.Y || it.W <= 0 || it.H <= 0 {
			continue
		}
		if it.Label == "•" {
			if dot.W != 0 {
				return editMark{}, false
			}
			dot = it
		} else if it.Label != "" && (w.Name == it.Label || strings.HasPrefix(w.Name, it.Label+" ")) {
			// A tab can repeat the window caption. Exclude only a label
			// fully inside a same-named tab. Other duplicates stay ambiguous.
			if slices.ContainsFunc(w.Items, func(tab Item) bool {
				return tab.Role == "page tab" && tab.Label == it.Label &&
					tab.X <= it.X && tab.Y <= it.Y && it.X+it.W <= tab.X+tab.W && it.Y+it.H <= tab.Y+tab.H
			}) {
				continue
			}
			if title.W != 0 {
				return editMark{}, false
			}
			title = it
		}
	}
	if title.W == 0 || dot.W != 0 && (dot.Y != title.Y || dot.H != title.H || dot.X+dot.W != title.X) {
		return editMark{}, false
	}
	return editMark{x: title.X, y: title.Y, w: title.W, h: title.H}, dot.W != 0
}

// Learn a change indicator only when it appears during a verified edit.
// Keep it across subsequent verified changes to that same document.
func (e editLocation) afterChange(before, after Window, lease uint64) editMark {
	a, wasMarked := documentMark(before)
	b, marked := documentMark(after)
	if a != b || !marked || !sameSurface(before, after) ||
		wasMarked && (e.mark != a || !e.sameEditor(before, after, lease, false)) {
		return editMark{}
	}
	return b
}

// Called only after the complete, previously edited field has been read
// back unchanged in the same window, focus and sharing generation.
func (e editLocation) markerCleared(before, after Window) bool {
	if e.mark == (editMark{}) {
		return false
	}
	a, wasMarked := documentMark(before)
	b, marked := documentMark(after)
	return a == e.mark && b == a && wasMarked && !marked
}
