//go:build darwin && cgo

package integration

import (
	"image"
	"slices"
	"testing"

	"orb.local/core/ink"
)

// Construct submitted marks without using the application planner or host
// receipts. A hidden repaint and a deletion can have identical pixels.
func TestSceneCoverControls(t *testing.T) {
	block := func(x, y, w int, color string) ink.Stroke {
		return ink.Stroke{Tool: "pen", Color: color, Width: 2, Points: []ink.Point{{X: x, Y: y, Color: color, Fill: true}, {X: x + w, Y: y}, {X: x + w, Y: y + w}, {X: x, Y: y + w}, {X: x, Y: y}}}
	}
	board := ink.Stroke{Tool: "pen"}
	for i := 0; i < 9; i++ {
		p := block(i%3*240, i/3*240, 240, []string{"gray", "white"}[i%2]).Points
		p[0].Move = i > 0
		board.Points = append(board.Points, p...)
	}
	base := ink.Scene{Marks: []ink.Stroke{board}}
	overlays := func(first string, cover int) ink.Scene {
		marks := []ink.Stroke{board, block(560, 320, 80, "blue")}
		if first != "" {
			marks = append(marks, block(80, 320, 80, first))
		}
		if cover >= 0 {
			marks = append(marks, block(40+cover*240, 280, 160, "green"))
		}
		return ink.Scene{Marks: marks}
	}
	inserts, covered, hidden, open := overlays("blue", -1), overlays("blue", 0), overlays("orange", 0), overlays("orange", 1)
	reversed := overlays("orange", 0)
	reversed.Marks[2], reversed.Marks[3] = reversed.Marks[3], reversed.Marks[2]
	for _, tc := range []struct {
		effect        string
		before, after ink.Scene
		ok            bool
	}{
		{"scene_inserts", base, inserts, true}, {"scene_cover", inserts, covered, true}, {"scene_hidden", covered, hidden, true}, {"scene_reveal", hidden, open, true},
		{"scene_hidden", covered, covered, false}, {"scene_hidden", covered, reversed, false}, {"scene_hidden", covered, overlays("", 0), false}, {"scene_reveal", hidden, overlays("blue", 1), false}, {"scene_still", open, open, false},
	} {
		err := checkSceneActivity("canopy", tc.effect, tc.before, tc.after, []ink.Scene{tc.after}, []string{"ink_ready"})
		if (err == nil) != tc.ok {
			t.Errorf("%s expected %t, got %v", tc.effect, tc.ok, err)
		}
	}
	if checkSceneActivity("canopy", "scene_hidden", covered, hidden, nil, []string{"ink_ready"}) == nil {
		t.Error("accepted receipt without paint")
	}
	var r judgeTurn
	describeSceneActivity(&r, "canopy", hidden)
	if len(r.Cells) != 2 || r.Cells["A2"] != "rectangle paint=orange bounds=(80,320)-(160,400). rectangle paint=green bounds=(40,280)-(200,440). " {
		t.Fatal("lost layer order or lower paint", r)
	}
}

func TestSceneRouteAlternatives(t *testing.T) {
	marker := func(c cell) activityView {
		return activityView{items: map[cell][]activityMark{
			{2, 2}: {{color: "orange", glyph: "▲"}}, {5, 3}: {{color: "red", glyph: "▲"}}, c: {{color: "purple", glyph: "✈", box: image.Rect(0, 0, 20, 20)}},
		}}
	}
	base := marker(cell{3, 2})
	for _, tc := range []struct {
		next  cell
		valid bool
	}{{cell{3, 1}, true}, {cell{4, 2}, true}, {cell{3, 3}, true}, {cell{2, 2}, false}, {cell{3, 2}, false}, {cell{4, 3}, false}} {
		if (checkRoute("scene_detour", base, marker(tc.next)) == nil) != tc.valid {
			t.Error(tc)
		}
	}
	east := marker(cell{4, 2})
	if checkRoute("scene_continue", east, base) == nil || checkRoute("scene_continue", east, marker(cell{4, 1})) != nil {
		t.Error("failed changed constraint")
	}
}

func TestSceneExchangeAlternatives(t *testing.T) {
	play := func(from, to cell) activityView {
		v := activityView{items: map[cell][]activityMark{}}
		for i, row := range []string{"♖♘♗♕♔♗♘♖", "♙♙♙♙ ♙♙♙", "", "", "    ♙", "    ♟", "♟♟♟♟ ♟♟♟", "♜♞♝♛♚♝♞♜"} {
			color := "white"
			if i >= 5 {
				color = "black"
			}
			for j, g := range []rune(row) {
				if g != ' ' {
					v.items[cell{j + 1, i + 1}] = []activityMark{{glyph: string(g), color: color}}
				}
			}
		}
		if from != to {
			v.items[to] = v.items[from]
			delete(v.items, from)
		}
		return v
	}
	before := play(cell{}, cell{})
	for _, tc := range []struct {
		from, to cell
		valid    bool
	}{
		{cell{7, 8}, cell{6, 6}, true}, {cell{1, 7}, cell{1, 5}, true}, {cell{6, 8}, cell{2, 4}, true}, {cell{4, 8}, cell{8, 4}, true},
		{cell{5, 6}, cell{5, 5}, false}, {cell{5, 6}, cell{5, 4}, false}, {cell{1, 8}, cell{1, 6}, false}, {cell{2, 1}, cell{3, 3}, false}, {cell{1, 7}, cell{1, 7}, false},
	} {
		if (checkExchange("scene_alternative", before, play(tc.from, tc.to)) == nil) != tc.valid {
			t.Error(tc)
		}
	}
	wrong := play(cell{1, 7}, cell{1, 6})
	wrong.items[cell{1, 6}][0].color = "white"
	if checkExchange("scene_alternative", before, wrong) == nil {
		t.Error("wrong side paint escaped")
	}
}

func TestSceneSemanticRegistry(t *testing.T) {
	for _, tc := range sceneActivityCases() {
		if !slices.ContainsFunc(reviewCases(), func(item scenario) bool {
			return item.name == tc.name && item.audio == tc.audio && slices.Equal(item.turns, tc.turns)
		}) {
			t.Error(tc.name)
		}
	}
}
