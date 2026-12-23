package macos

import (
	"context"
	"image"
	"slices"
	"testing"
	"testing/synctest"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

// Capture the exact frames before invoking AppKit. Starting a new renderer
// for each synchronous paint would itself change the playback clock.
func TestCanvasTranslationOffscreen(t *testing.T) {
	var original, duplicate ink.Scene
	var frames []ink.Scene
	synctest.Test(t, func(t *testing.T) {
		d := computer.Display{ID: 1, W: 600, H: 400}
		b := computer.DisplayBoard{
			Current:  func(context.Context) (computer.Display, error) { return d, nil },
			Revision: func() uint64 { return 1 },
			Paint: func(_ context.Context, _ computer.Display, s ink.Scene, _ uint64) error {
				frames = append(frames, s)
				return nil
			},
		}
		draw := func(id, path, base, prior, retire string) ink.Scene {
			t.Helper()
			frame := b.Step(t.Context(), protocol.ComputerStep{Op: protocol.DisplayBegin, PriorInk: base}).Frame
			frames = nil
			r := b.Step(t.Context(), protocol.ComputerStep{
				Op: protocol.DisplayInk, Frame: frame, PriorInk: prior, RetireInk: retire, TranslateInk: prior != "",
				Ink: &ink.Update{ID: id, Phase: "ready", Tool: "pen", Square: true, Path: path, Replace: prior != ""},
			})
			if r.Status != "ink_ready" || r.Translated != (prior != "") || r.Retired != (retire != "") || len(frames) == 0 {
				t.Fatal("unconfirmed drawing", r)
			}
			return frames[len(frames)-1]
		}
		const sibling = "red@2605:60,150 260,350"
		const destination = "blue@2602:400,150 600,350"
		draw("base", "gray!:10,10 990,10 990,990 10,990 10,10", "", "", "")
		original = draw("pair", sibling+" | blue@2602:400,650 600,850", "base", "", "")
		duplicate = draw("copy", destination, "base", "", "")
		draw("correction", sibling+" | "+destination, "", "pair", "copy")
	})
	checkCanvasTranslation(t, original, duplicate, frames)
}

// Compare every pixel against the board and stationary symbol alone.
// Any changed sibling, second copy or remnant enlarges the difference
// beyond the footprint of the original moving glyph.
func checkCanvasTranslation(t *testing.T, original, duplicate ink.Scene, frames []ink.Scene) {
	t.Helper()
	if len(original.Marks) != 2 || len(original.Marks[1].Points) != 4 || len(frames) < 3 {
		t.Fatal("expected two symbols and intermediate motion")
	}
	paint := offscreenCanvas(t)
	stationary := original.Marks[1]
	i := slices.IndexFunc(stationary.Points, func(p ink.Point) bool { return p.Glyph == "★" })
	if i != 0 && i != 2 {
		t.Fatal("missing stationary star")
	}
	stationary.Points = slices.Clone(stationary.Points[i : i+2])
	stationary.Points[0].Move = false
	background := paint(ink.Scene{Marks: []ink.Stroke{original.Marks[0], stationary}})
	noSymbols := paint(ink.Scene{Marks: original.Marks[:1]})
	difference := func(img image.Image) (image.Rectangle, int) {
		t.Helper()
		var box image.Rectangle
		count := 0
		for y := range background.Bounds().Dy() {
			for x := range background.Bounds().Dx() {
				if img.At(x, y) != background.At(x, y) {
					box = box.Union(image.Rect(x, y, x+1, y+1))
					count++
				}
			}
		}
		return box, count
	}
	star, n := difference(noSymbols)
	start, pixels := difference(paint(original))
	both, total := difference(paint(duplicate))
	if n < 100 || pixels < 100 || star.Max.X >= start.Min.X || both.Dy() < 2*start.Dy() || total < 17*pixels/10 {
		t.Fatal("missing reference star or duplicate", star, start, both)
	}
	last := start.Min.Y
	positions := map[int]bool{}
	for j, s := range frames {
		box, count := difference(paint(s))
		if box.Min.X < start.Min.X-2 || box.Max.X > start.Max.X+2 ||
			box.Dx() < start.Dx()-2 || box.Dy() < start.Dy()-2 || box.Dy() > start.Dy()+2 ||
			count < 8*pixels/10 || count > 12*pixels/10 || box.Min.Y > last+1 || box.Min.Y < both.Min.Y-1 {
			t.Fatalf("frame %d changed sibling, left a ghost, lost or reversed the glyph: start=%v (%d pixels), now=%v (%d)", j, start, pixels, box, count)
		}
		last = box.Min.Y
		positions[last] = true
	}
	if len(positions) < 3 || last != both.Min.Y {
		t.Fatalf("incomplete travel to %d: positions=%v", both.Min.Y, positions)
	}
	t.Logf("AppKit rendered %d motion frames with %d distinct positions, y=%d to %d, unchanged sibling and no duplicate", len(frames), len(positions), start.Min.Y, last)
}
