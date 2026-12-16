package computer

import (
	"context"
	"image"
	"testing"
	"testing/synctest"
)

func TestCellMustBeUniqueAndInsideAnUnobstructedGrid(t *testing.T) {
	grid := Item{ID: 1, Role: "AXGrid", Focused: true, X: 110, Y: 220, W: 120, H: 80}
	w := Window{X: 100, Y: 200, W: 200, H: 120, Items: []Item{grid}}
	size := image.Pt(400, 240)
	word := cellWord{"Green", 0.98, 42, 68, 52, 20}
	hit, ok := matchCell(w, grid, size, []cellWord{word}, "Green")
	if !ok || hit.X != 121 || hit.Y != 234 || hit.W != 26 || hit.H != 10 || hit.Label != "Green" || hit.ID != grid.ID {
		t.Fatal(hit)
	}
	for _, words := range [][]cellWord{
		{word, word}, {word, {"Green", .3, 140, 70, 40, 20}}, {{"Green", .2, 40, 64, 50, 20}},
		{{"Green", 1, 15, 48, 50, 20}}, {{"Green", 1, 44, 220, 12, 15}},
		{{"Greener", 1, 42, 68, 52, 20}}, {{"GREEN", 1, 42, 68, 52, 20}},
	} {
		if _, ok := matchCell(w, grid, size, words, "Green"); ok {
			t.Fatal(words)
		}
	}
	for _, it := range []Item{
		{ID: 2, Role: "AXButton", X: 136, Y: 226, W: 18, H: 24},
		{ID: 2, Role: "AXTextArea", Focused: true},
	} {
		w.Items = []Item{grid, it}
		if _, ok := matchCell(w, grid, size, []cellWord{word}, "Green"); ok {
			t.Fatal(it)
		}
	}
	for _, s := range []string{"", " ", "Blue Green", "A\nB", "31,22", "0.7", "\u202e12"} {
		if cellToken(s) {
			t.Fatal(s)
		}
	}
}

func TestGridStopsBeforeReviewWithoutLiveCellProof(t *testing.T) {
	for _, mode := range []string{"no-picture", "revoked", "different-image", "double-click", "empty", "refreshed", "masked"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				d := fixture()
				d.w.Items[1].Role = "AXTable"
				d.w.Items[1].Focused = true
				d.w.NoPreview = mode == "masked"
				lease := uint64(1)
				s := Session{Driver: d, Sharing: func() uint64 { return lease }, Review: func(context.Context, Review) bool { t.Fatal("unverified review"); return false }}
				s.Start(true)
				defer s.Stop()
				view := s.Step(ctx, step{Op: "observe"})
				pictures := 0
				if mode != "no-picture" {
					s.Preview(ctx, view.Frame, func(context.Context, Window) ([]byte, error) {
						pictures++
						return drawing(t, 700, pictures == 1), nil
					})
				}
				p := step{Op: "click", Target: 2, Frame: view.Frame, Text: "Blue"}
				switch mode {
				case "revoked":
					lease += 2
				case "double-click":
					p.Op = "double_click"
				case "empty":
					p.Text = ""
				case "refreshed":
					p.Frame = s.Step(ctx, step{Op: "observe"}).Frame
				}
				s.Step(ctx, p)
				s.Step(ctx, p)
				if d.actions != 0 || (pictures == 2) != (mode == "different-image") || s.picture.capture != nil {
					t.Fatal(mode, pictures, d.actions)
				}
			})
		})
	}
}
