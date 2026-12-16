package computer

import (
	"context"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

func TestExactCaptionUsesOneVisibleRun(t *testing.T) {
	w := Window{X: 40, Y: 20, W: 210, H: 120}
	size := image.Pt(420, 240)
	a := cellWord{"North", .95, 20, 30, 42, 18}
	b := cellWord{"Bay!", .91, 70, 32, 40, 18}
	got, ok := matchCaption(w, size, []cellWord{a, b}, "North Bay!")
	if !ok || got.X != 50 || got.Y != 35 || got.W != 45 || got.H != 10 {
		t.Fatal(got)
	}
	for _, s := range []string{"", "North bay!", "North Bay", " North", "North\nBay!", "a b c d e f g", strings.Repeat("船", 73)} {
		if _, ok := matchCaption(w, size, []cellWord{a, b}, s); ok {
			t.Fatal(s)
		}
	}
	for _, words := range [][]cellWord{
		{a, b, a, b}, {a, b, a, {"Bay!", .1, 70, 32, 40, 18}},
		{a, {"Bay!", math.NaN(), 70, 32, 40, 18}}, {a, {"Bay!", .9, 70, 49, 40, 18}},
		{a, {"Bay!", .9, 150, 32, 40, 18}}, {a, {"Bay!", .9, 70, 32, 390, 18}},
		{a, {"Bay!", .9, 6, 32, 40, 18}}, {a, {"Bay!", .5, 70, 32, 40, 18}},
	} {
		if _, ok := matchCaption(w, size, words, "North Bay!"); ok {
			t.Fatal(words)
		}
	}
	w.NoPreview = true
	if _, ok := matchCaption(w, size, []cellWord{a, b}, "North"); ok {
		t.Fatal("protected caption")
	}
}

func TestCaptionDoesNotAuthorizeInputOrReuseAFrame(t *testing.T) {
	for _, p := range []step{
		{Op: "click", Target: 1}, {Op: "key", Key: "save"}, {Op: "stop"}, {Op: "clear"},
		{Op: "highlight", Target: 2}, {Op: "circle", Text: "abc"}, {Op: "arrow", To: 1},
		{Op: "note", Target: 1, Text: "abc"}, {Op: "observe", Query: "abc"},
		{Op: "circle", ContinueUndo: true}, {Op: "replace", Target: 1, Old: "a", Text: "b"},
	} {
		d := fixture()
		s := Session{Driver: d}
		s.Start(false)
		p.VisibleText = "West"
		p.Frame = s.Step(t.Context(), step{Op: "observe"}).Frame
		if _, ok := proposal(d.w, p); ok || !strings.HasPrefix(s.Step(t.Context(), p).Status, "invalid_step") || d.actions != 0 {
			t.Fatal(p)
		}
		s.Stop()
	}
	for _, mode := range []string{"no-picture", "revoked", "different", "masked", "moved", "new-frame", "revoked-during-check"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				lease := uint64(1)
				s := Session{Driver: d, Sharing: func() uint64 { return lease }}
				s.Start(true)
				defer s.Stop()
				ctx := t.Context()
				frame := s.Step(ctx, step{Op: "observe"}).Frame
				captures := 0
				if mode != "no-picture" {
					s.Preview(ctx, frame, func(context.Context, Window) ([]byte, error) {
						captures++
						if mode == "revoked-during-check" && captures == 2 {
							lease += 2
						}
						return drawing(t, 700, captures == 1), nil
					})
				}
				switch mode {
				case "revoked":
					lease += 2
				case "masked":
					d.w.NoPreview = true
				case "moved":
					d.w.X++
				case "new-frame":
					frame = s.Step(ctx, step{Op: "observe"}).Frame
				}
				p := step{Op: "circle", Frame: frame, VisibleText: "West"}
				first := s.Step(ctx, p)
				second := s.Step(ctx, p)
				if first.Status == "highlighted" || second.Status == "highlighted" || d.actions != 0 || s.picture.capture != nil ||
					(mode == "different") != (captures == 3) || mode == "revoked-during-check" && captures != 2 {
					t.Fatal(first.Status, second.Status, captures)
				}
			})
		})
	}
}

func TestFocusedCellKeepsToolbarWithoutChangingTree(t *testing.T) {
	items := make([]Item, 100)
	for i := range items {
		items[i] = Item{ID: i + 1, Role: "label"}
	}
	items[0] = Item{ID: 1, Role: "table cell", Focused: true, Y: 120}
	items[1] = Item{ID: 2, Selected: true}
	items[99] = Item{ID: 100, Role: "toggle button", Label: "Wrap", Y: 98}
	original := slices.Clone(items)
	out := visibleItems(items)
	if len(out) != 64 || out[63].ID != 64 || out[63].Label != "Wrap" || !out[0].Focused || !out[1].Selected || !slices.Equal(items, original) {
		t.Fatal("unstable view")
	}
	items[0].Focused = false
	if visibleItems(items)[63].Label == "Wrap" {
		t.Fatal("unrelated switch promoted")
	}
}
