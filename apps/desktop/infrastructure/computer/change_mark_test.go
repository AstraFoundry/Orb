package computer

import (
	"testing"
	"time"
)

func TestEditorIndicatorMustAppearThenClear(t *testing.T) {
	for _, native := range []bool{false, true} {
		d := editor()
		d.w.Name = "Notes.txt - Editor"
		on, off := true, false
		title := Item{ID: 3, Role: "label", Label: "Notes.txt", X: 50, Y: 45, W: 100, H: 16}
		dot := Item{ID: 4, Role: "label", Label: "•", X: 44, Y: 45, W: 6, H: 16}
		if native {
			d.w.Edited = &off
			d.w.Title = "Notes.txt"
		} else {
			d.w.Items = append(d.w.Items, title)
		}
		clean, _ := d.Read(t.Context())
		if native {
			d.w.Edited = &on
		} else {
			d.w.Items = append(d.w.Items, dot)
		}
		d.w.Items[0].Value += "!"
		dirty, _ := d.Read(t.Context())
		e := editLocation{at: time.Now(), line: 1, lease: 3}
		if e.afterChange(dirty, dirty, 3) != (editMark{}) {
			t.Fatal("pre-existing marker")
		}
		e.mark = e.afterChange(clean, dirty, 3)
		if e.mark == (editMark{}) || e.afterChange(dirty, dirty, 3) != e.mark {
			t.Fatal("lost indicator")
		}
		clean.Items[0].Value = dirty.Items[0].Value
		if same(clean, dirty) || !e.visible(dirty, clean, 3) || !e.markerCleared(dirty, clean) || e.markerCleared(dirty, dirty) {
			t.Fatal("wrong transition")
		}
		if e.visible(dirty, clean, 4) {
			t.Fatal("changed share")
		}
		clean.Items[0].Value += "?"
		if e.visible(dirty, clean, 3) {
			t.Fatal("content changed")
		}
		if native {
			clean.Edited = nil
		} else {
			clean.Items = clean.Items[:2]
		}
		if e.markerCleared(dirty, clean) {
			t.Fatal("lost attribute or title")
		}
	}
}

func TestUnrelatedBulletIsNotAnEditMark(t *testing.T) {
	w := editor().w
	w.Name = "File - Editor"
	w.Items = append(w.Items, Item{Role: "label", Label: "File", X: 66, Y: 45, W: 45, H: 15}, Item{Role: "label", Label: "•", X: 32, Y: 45, W: 6, H: 15})
	if mark, _ := documentMark(w); mark != (editMark{}) {
		t.Fatal("unrelated label")
	}
}

func TestTabCaptionMustBeContained(t *testing.T) {
	w := editor().w
	w.Name = "Document - Editor"
	w.Items[0].Y = 119
	w.Items = append(w.Items,
		Item{Role: "label", Label: "Document", X: 66, Y: 45, W: 45, H: 15},
		Item{Role: "label", Label: "•", X: 60, Y: 45, W: 6, H: 15},
		Item{Role: "label", Label: "Document", X: 49, Y: 91, W: 45, H: 15},
		Item{Role: "page tab", Label: "Document", X: 32, Y: 88, W: 78, H: 22})
	if _, changed := documentMark(w); !changed {
		t.Fatal("tab hid change mark")
	}
	for _, move := range []func(*Item){func(it *Item) { it.W = 10 }, func(it *Item) { it.Label = "Other" }, func(it *Item) { it.Role = "panel" }} {
		saved := w.Items[len(w.Items)-1]
		move(&w.Items[len(w.Items)-1])
		if m, _ := documentMark(w); m != (editMark{}) {
			t.Fatal("ambiguous titles")
		}
		w.Items[len(w.Items)-1] = saved
	}
}
