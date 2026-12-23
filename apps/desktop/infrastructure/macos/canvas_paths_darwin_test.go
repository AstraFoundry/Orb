package macos

import (
	"image"
	"strings"
	"testing"

	"orb.local/core/ink"
)

// The backing, geometry and cover all use the public path protocol.
// No grid, semantic identifier, generated outline or glyph is required.
func TestCanvasPathContrastOffscreen(t *testing.T) {
	paint := offscreenCanvas(t)
	add := func(scene ink.Scene, id, path string) ink.Scene {
		t.Helper()
		s, _, err := scene.Apply(ink.Update{ID: id, Tool: "pen", Width: 4, Phase: "ready", Path: path})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	const field = "!:0,0 1000,0 1000,1000 0,1000 0,0"
	const shape = "!:120,130 420,200 300,350 390,570 150,500 120,130"
	const line = ":510,140 745,365 850,140"
	const cover = "orange!:70,90 920,90 920,810 70,810 70,90"
	for _, color := range []string{"white", "black", "teal"} {
		t.Run(color, func(t *testing.T) {
			base := add(ink.Scene{}, "base", color+field)
			content := color + shape + " | " + color + line
			objects := add(base, "objects", content)
			back, result := paint(base), paint(objects)
			for _, box := range []image.Rectangle{image.Rect(60, 40, 270, 250), image.Rect(290, 40, 540, 160)} {
				if n := pathDiff(back, result, box); n < 100 {
					t.Errorf("lost perimeter of %v with %d distinct pixels", box, n)
				}
			}
			for _, p := range []image.Point{{X: 140, Y: 125}, {X: 447, Y: 145}} {
				if result.At(p.X, p.Y) != back.At(p.X, p.Y) {
					t.Errorf("changed original interior paint at %v", p)
				}
			}
			hidden := paint(add(objects, "cover", cover))
			expected := paint(add(base, "cover", cover))
			if n := pathDiff(hidden, expected, hidden.Bounds()); n != 0 {
				t.Errorf("hidden object leaked %d pixels", n)
			}
		})
	}
	// An intervening opaque layer makes the upper paths distinguishable.
	// A buried paint with the original color must not introduce an outline.
	base := add(ink.Scene{}, "base", "black"+field)
	under := add(base, "middle", "white"+field)
	content := "black" + shape + " | black" + line
	result := paint(add(under, "objects", content))
	alone := paint(add(add(ink.Scene{}, "middle", "white"+field), "objects", content))
	if n := pathDiff(result, alone, image.Rect(5, 5, 595, 395)); n != 0 {
		t.Errorf("buried paint changed %d pixels", n)
	}
	// A flush opaque replacement has no margin to absorb decoration.
	const box = "!:200,250 600,250 600,750 200,750 200,250"
	for _, paints := range [][2]string{{"black", "white"}, {"white", "black"}} {
		front := paint(add(base, "front", paints[1]+box))
		lower := add(base, "lower", paints[0]+box)
		both := paint(add(lower, "front", paints[1]+box))
		if n := pathDiff(front, both, front.Bounds()); n != 0 {
			t.Errorf("flush %s cover leaked %d pixels", paints[1], n)
		}
	}
	// Respect a separate authored stroke around a filled path.
	outline := "white" + strings.TrimPrefix(shape, "!")
	explicit := paint(add(base, "top", "black"+shape+" | "+outline))
	lineOnly := paint(add(base, "top", outline))
	if n := pathDiff(explicit, lineOnly, explicit.Bounds()); n != 0 {
		t.Errorf("altered explicit stroke at %d pixels", n)
	}
	// Cross a coverage word with strokes ending at opposite canvas
	// boundaries. The most recent matching undercoat must win.
	padding := strings.Repeat("teal:0,0 0,1000 | ", 64)
	full := add(base, "full", padding+"white"+field)
	whiteLine := "white:860,840 1000,1000"
	footprint := image.Rect(500, 320, 600, 400)
	if n := pathDiff(paint(full), paint(add(full, "far", whiteLine)), footprint); n < 75 {
		t.Errorf("lost far-edge path across coverage words at %d pixels", n)
	}
	// A single mark can mix fills and lines after a lift.
	same := paint(add(ink.Scene{}, "all", "black"+field+" | "+content))
	split := paint(add(base, "objects", content))
	if n := pathDiff(same, split, same.Bounds()); n != 0 {
		t.Errorf("lift changed %d pixels", n)
	}
}

func pathDiff(a, b image.Image, box image.Rectangle) int {
	var count int
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if a.At(x, y) != b.At(x, y) {
				count++
			}
		}
	}
	return count
}
