//go:build darwin && cgo

package integration

import (
	"testing"

	"orb.local/core/ink"
)

func TestCollectionSwatchControls(t *testing.T) {
	makeScene := func(first, second, third string, dy1, dy3 int) ink.Scene {
		var s ink.Scene
		for i, paint := range []string{first, second, third, "orange"} {
			x := 100 * i
			y := []int{dy1, 0, dy3, 0}[i]
			s.Marks = append(s.Marks, ink.Stroke{Points: []ink.Point{{X: x, Y: y, Fill: true, Color: paint}, {X: x + 80, Y: y}, {X: x + 80, Y: y + 40}, {X: x, Y: y + 40}, {X: x, Y: y}}})
		}
		return s
	}
	base := makeScene("blue", "blue", "blue", 0, 0)
	edited := makeScene("purple", "blue", "purple", 0, 0)
	for _, tc := range []struct {
		effect        string
		before, after ink.Scene
		ok            bool
	}{
		{"swatch_start", ink.Scene{}, base, true},
		{"swatch_choose", base, edited, true},
		{"swatch_choose", base, makeScene("red", "blue", "red", 0, 0), true},
		{"swatch_choose", base, makeScene("purple", "purple", "purple", 0, 0), false},
		{"swatch_choose", base, makeScene("purple", "blue", "blue", 0, 0), false},
		{"swatch_choose", base, base, false},
		{"swatch_lower", edited, makeScene("purple", "blue", "purple", 30, 30), true},
		{"swatch_lower", edited, makeScene("purple", "blue", "purple", 47, 47), true},
		{"swatch_lower", edited, makeScene("purple", "blue", "purple", 30, 42), false},
		{"swatch_restore", edited, base, true},
		{"swatch_still", edited, edited, false},
	} {
		err := checkCollection(tc.effect, tc.before, tc.after, []ink.Scene{tc.after}, []string{"ink_ready"})
		if (err == nil) != tc.ok {
			t.Fatalf("%s want=%t error=%v", tc.effect, tc.ok, err)
		}
	}
}

func TestCollectionTrayControls(t *testing.T) {
	tray := func(cols, rows int) ink.Scene {
		var points []ink.Point
		for i := 0; i < rows*cols; i++ {
			x, y := 100*(i%cols), 100*(i/cols)
			points = append(points, ink.Point{X: x, Y: y, Move: i > 0, Fill: true, Color: []string{"white", "gray"}[i%2]}, ink.Point{X: x + 100, Y: y}, ink.Point{X: x + 100, Y: y + 100}, ink.Point{X: x, Y: y + 100}, ink.Point{X: x, Y: y})
		}
		return ink.Scene{Marks: []ink.Stroke{{Points: points}}}
	}
	load := func(first, second, third string, left, right int) ink.Scene {
		s := tray(5, 3)
		for i, g := range []string{"◆", "●", "▲", "✚"} {
			x, y := 100*i, []int{left, 200, right, 0}[i]
			s.Marks = append(s.Marks, ink.Stroke{Points: []ink.Point{{X: x + 10, Y: y + 10, Glyph: g, Color: []string{first, second, third, "green"}[i]}, {X: x + 90, Y: y + 90}}})
		}
		return s
	}
	before := load("blue", "blue", "blue", 200, 200)
	red := load("red", "blue", "red", 200, 200)
	for _, tc := range []struct {
		effect        string
		before, after ink.Scene
		ok            bool
	}{
		{"tray_start", ink.Scene{}, tray(3, 2), true},
		{"tray_resize", tray(3, 2), tray(5, 3), true},
		{"tray_resize", tray(3, 2), tray(3, 2), false},
		{"tray_load", tray(5, 3), before, true},
		{"tray_subset", before, red, true},
		{"tray_subset", before, load("red", "red", "red", 200, 200), false},
		{"tray_lift", red, load("red", "blue", "red", 100, 100), true},
		{"tray_lift", red, load("red", "blue", "red", 0, 0), false},
		{"tray_lift", red, load("red", "blue", "red", 100, 200), false},
	} {
		if err := checkTray(tc.effect, tc.before, tc.after); (err == nil) != tc.ok {
			t.Fatalf("%s want=%t error=%v", tc.effect, tc.ok, err)
		}
	}
	var r judgeTurn
	describeCollection(&r, red)
	if len(r.Cells) != 4 || r.Cells["A1"] != "◆ paint=red" {
		t.Fatal(r)
	}
}
