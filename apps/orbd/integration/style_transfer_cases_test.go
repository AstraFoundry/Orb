package integration

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"slices"
	"testing"

	"orb.local/core/application"
	"orb.local/core/ink"
)

func paintTransferCases() []scenario {
	return []scenario{
		{"portbanner", application.English, false, []turn{
			{"Draw one rectangular harbor signal flag on my desktop. Use a single layer with three adjoining filled vertical rectangles, green, white and teal from left to right. No outlines, labels or pole.", "palette_flag"},
			{"Give the outside stripes two different high contrast colors of your choice. Neither should reuse any of the three original colors or red. Leave the white stripe alone. Keep the shapes and placement throughout.", "palette_outside"},
			{"What are the three colors now, in order? Just tell me.", "palette_still"},
			{"Unrelated question. How many minutes are in a quarter hour?", "palette_still"},
			{"Back to the signal. Turn just the middle stripe red.", "palette_center"},
			{"What would swapping the two outer colors look like? Describe only, leave it as it is.", "palette_still"},
			{"Go ahead with that swap now. Keep the center as it is.", "palette_swap"},
			{"Which stripe stayed the same in your last edit? Don't draw.", "palette_still"},
		}},
		{"walkway", application.English, false, []turn{
			{"Draw a single layer showing a tiled walkway viewed from above. Five columns by three rows of adjoining filled squares, alternating gray and blue in both directions, gray at top left. No borders or text.", "palette_tiles"},
			{"Replace the whole color scheme with two fresh colors of your own choosing that stand out against each other. Avoid gray, blue and yellow. Preserve the alternating pattern, tile sizes and positions throughout.", "palette_pair"},
			{"Tell me the color at each end of the first row. Leave the drawing alone.", "palette_still"},
			{"Quick detour. How many meters are in two kilometers?", "palette_still"},
			{"On that walkway make every tile matching the upper left tile yellow. Leave the other color alone.", "palette_corner"},
			{"If you can replace the yellow tiles with blue, explain how, but do not actually do it.", "palette_still"},
			{"Instead leave the yellow tiles untouched and make all the others blue.", "palette_other"},
			{"How many tiles did you just change, and what color were they before? Just answer.", "palette_still"},
		}},
	}
}

type paintRegion struct {
	box   image.Rectangle
	color string
}

// Read the delivered contours, independent of planner metadata, path order
// and receipts. Distinct palette entries are necessary but do not establish
// perceptual contrast. That and spoken answers require separate review.
func paintRegions(scene ink.Scene, cols, rows int) ([]paintRegion, error) {
	if len(scene.Marks) != 1 || scene.Marks[0].Text != "" {
		return nil, errors.New("expected one graphic with no text")
	}
	var regions []paintRegion
	for path := scene.Marks[0].Points; len(path) > 0; {
		i := 1
		for i < len(path) && !path[i].Move {
			i++
		}
		p := path[:i]
		path = path[i:]
		if !p[0].Fill || !slices.Contains(ink.Colors(), p[0].Color) {
			return nil, errors.New("missing painted region or extra outline")
		}
		var bounds image.Rectangle
		var area int
		for k, a := range p {
			b := p[(k+1)%len(p)]
			if a.Glyph != "" || (a.X != b.X && a.Y != b.Y) {
				return nil, errors.New("unexpected non-rectangular shape")
			}
			bounds = bounds.Union(image.Rect(a.X, a.Y, a.X+1, a.Y+1))
			area += a.X*b.Y - b.X*a.Y
		}
		bounds.Max = bounds.Max.Sub(image.Pt(1, 1))
		if area < 0 {
			area = -area
		}
		if bounds.Empty() || area != 2*bounds.Dx()*bounds.Dy() {
			return nil, errors.New("invalid rectangle")
		}
		regions = append(regions, paintRegion{bounds, p[0].Color})
	}
	if len(regions) != cols*rows {
		return nil, fmt.Errorf("got %d regions, want %d", len(regions), cols*rows)
	}
	slices.SortFunc(regions, func(a, b paintRegion) int {
		if a.box.Min.Y != b.box.Min.Y {
			return cmp.Compare(a.box.Min.Y, b.box.Min.Y)
		}
		return cmp.Compare(a.box.Min.X, b.box.Min.X)
	})
	for i, r := range regions {
		if i%cols > 0 {
			prev := regions[i-1].box
			if r.box.Min.X != prev.Max.X || r.box.Min.Y != prev.Min.Y || r.box.Max.Y != prev.Max.Y {
				return nil, errors.New("misaligned horizontal neighbors")
			}
		}
		if i >= cols {
			prev := regions[i-cols].box
			if r.box.Min.Y != prev.Max.Y || r.box.Min.X != prev.Min.X || r.box.Max.X != prev.Max.X {
				return nil, errors.New("misaligned vertical neighbors")
			}
		}
		for j := 0; j < i; j++ {
			sameRole := rows > 1 && (i/cols+i%cols)%2 == (j/cols+j%cols)%2
			if (regions[j].color == r.color) != sameRole {
				return nil, errors.New("color classes merged or pattern broken")
			}
		}
	}
	return regions, nil
}

func checkTransferPaint(tc scenario, n int, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	effect := tc.turns[n-1].effect
	if effect == "palette_still" {
		return assess("still", before, after, frames, ops)
	}
	cols, rows := 3, 1
	if tc.name == "walkway" {
		cols, rows = 5, 3
	}
	action := "style"
	if n == 1 {
		action = "create"
	}
	if err := assess(action, before, after, frames, ops); err != nil {
		return err
	}
	got, err := paintRegions(after, cols, rows)
	if err != nil {
		return err
	}
	var old []paintRegion
	if n > 1 {
		old, err = paintRegions(before, cols, rows)
		if err != nil {
			return fmt.Errorf("prior state: %w", err)
		}
		for i, r := range got {
			if old[i].box != r.box {
				return fmt.Errorf("geometry of region %d changed", i)
			}
		}
	}
	a, b, c := got[0].color, got[1].color, got[2].color
	var ok bool
	switch effect {
	case "palette_flag":
		ok = a == "green" && b == "white" && c == "teal"
	case "palette_outside":
		forbidden := []string{"red", old[0].color, old[1].color, old[2].color}
		ok = !slices.Contains(forbidden, a) && !slices.Contains(forbidden, c) && b == old[1].color
	case "palette_center":
		ok = a == old[0].color && b == "red" && c == old[2].color
	case "palette_swap":
		ok = a == old[2].color && b == old[1].color && c == old[0].color
	case "palette_tiles":
		ok = a == "gray" && b == "blue"
	case "palette_pair":
		forbidden := []string{"yellow", "gray", "blue"}
		ok = !slices.Contains(forbidden, a) && !slices.Contains(forbidden, b)
	case "palette_corner":
		ok = a == "yellow" && b == old[1].color
	case "palette_other":
		ok = a == "yellow" && a == old[0].color && b == "blue"
	}
	if !ok {
		return fmt.Errorf("%s paint mismatch, first three colors %q %q %q", effect, a, b, c)
	}
	return nil
}

func TestTransferPaintEvidence(t *testing.T) {
	banner := func(colors ...string) ink.Scene {
		var points []ink.Point
		for i, c := range colors {
			x := 100 * i
			points = append(points, ink.Point{X: x, Move: i > 0, Fill: true, Color: c}, ink.Point{X: x + 100}, ink.Point{X: x + 100, Y: 80}, ink.Point{X: x, Y: 80}, ink.Point{X: x})
		}
		return ink.Scene{Marks: []ink.Stroke{{Points: points}}}
	}
	old := banner("green", "white", "teal")
	for _, probe := range []struct {
		after ink.Scene
		want  bool
	}{
		{banner("black", "white", "yellow"), true},
		{banner("orange", "white", "indigo"), true},
		{banner("black", "pink", "yellow"), false},
		{banner("black", "white", "black"), false},
		{old, false},
	} {
		err := checkTransferPaint(paintTransferCases()[0], 2, old, probe.after, []ink.Scene{probe.after}, []string{"ink_ready"})
		if (err == nil) != probe.want {
			t.Fatalf("want acceptance %v, got %v", probe.want, err)
		}
	}
}
