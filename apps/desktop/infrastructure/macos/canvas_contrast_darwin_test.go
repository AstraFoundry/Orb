package macos

import (
	"fmt"
	"strings"
	"testing"

	"orb.local/core/ink"
)

// Keep the requested foreground paint intact. An interior on a matching
// backing and a distinguishable silhouette must coexist for every color.
func TestCanvasSymbolContrastOffscreen(t *testing.T) {
	paint := offscreenCanvas(t)
	var background, symbols []string
	colors := ink.Colors()
	const columns = 4
	rows := (len(colors) + columns - 1) / columns
	for i, color := range colors {
		x, y := i%columns*1000/columns, i/columns*1000/rows
		w, h := 1000/columns, 1000/rows
		background = append(background, fmt.Sprintf("%s!:%d,%d %d,%d %d,%d %d,%d %d,%d", color, x, y, x+w, y, x+w, y+h, x, y+h, x, y))
		symbols = append(symbols, fmt.Sprintf("%s@%X:%d,%d %d,%d", color, []rune("★▲●◆")[i%4], x+30, y+30, x+w-30, y+h-30))
	}
	appendLayer := func(in ink.Scene, id string, paths []string) ink.Scene {
		t.Helper()
		out, _, err := in.Apply(ink.Update{ID: id, Phase: "ready", Tool: "pen", Square: true, Path: strings.Join(paths, " | ")})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	base := appendLayer(ink.Scene{}, "base", background)
	items := appendLayer(ink.Scene{}, "items", symbols)
	merged := appendLayer(base, "items", symbols)
	under, isolated, scene := paint(base), paint(items), paint(merged)
	for i, color := range colors {
		x0, y0 := 100+(i%columns)*400/columns, (i/columns)*400/rows
		x1, y1 := 100+(1+i%columns)*400/columns, (1+i/columns)*400/rows
		var interior, edge int
		for y := y0 + 2; y < y1-2; y++ {
			for x := x0 + 2; x < x1-2; x++ {
				r, g, b, a := under.At(x, y).RGBA()
				r1, g1, b1, a1 := isolated.At(x, y).RGBA()
				if a1 == 65535 && a == a1 && r == r1 && g == g1 && b == b1 {
					interior++
				}
				r2, g2, b2, _ := scene.At(x, y).RGBA()
				if max(r, r2)-min(r, r2) > 16384 || max(g, g2)-min(g, g2) > 16384 || max(b, b2)-min(b, b2) > 16384 {
					edge++
				}
			}
		}
		if interior < 100 || edge < 25 {
			t.Errorf("lost %s fill or silhouette, interior=%d edge=%d", color, interior, edge)
		}
	}
}
