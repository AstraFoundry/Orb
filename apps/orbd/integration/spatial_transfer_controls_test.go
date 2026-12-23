//go:build darwin && cgo

package integration

import (
	"slices"
	"strings"
	"testing"

	"orb.local/core/ink"
)

// Positive and negative controls use hand-authored display endpoints. A
// receipt, a pause or an identical redraw is insufficient for a mutation.
func TestSpatialTransferControls(t *testing.T) {
	tri := func(x, y, h int, color string) ink.Stroke {
		return ink.Stroke{Tool: "pen", Color: color, Points: []ink.Point{
			{X: x, Y: y, Fill: true}, {X: x - 50, Y: y + h}, {X: x + 50, Y: y + h}, {X: x, Y: y},
		}}
	}
	banner := func(left, mid, right int) ink.Scene {
		return ink.Scene{Marks: []ink.Stroke{
			tri(500, 410+mid, 90, "green"), tri(220, 400+left, 100, "red"), tri(770, 380+right, 120, "purple"),
		}}
	}
	base := banner(0, 0, 0)
	open := banner(0, 0, 0)
	open.Marks[0].Points = open.Marks[0].Points[:3]
	if _, err := bannerPaths(open); err == nil {
		t.Error("an open stroke cannot certify a filled polygon")
	}
	highLeft, highRight := banner(-100, 0, 0), banner(0, 0, -120)
	lowLeft, lowRight := banner(100, 0, 0), banner(0, 0, 120)
	// Same motion with cyclic point order, subdivision, different
	// winding, path grouping and a different order of disjoint marks.
	grouped := ink.Scene{Marks: []ink.Stroke{{Tool: "pen", Points: []ink.Point{
		{X: 270, Y: 400, Color: "red", Fill: true}, {X: 220, Y: 400}, {X: 170, Y: 400}, {X: 220, Y: 300}, {X: 270, Y: 400},
	}}}}
	for _, i := range []int{2, 0} {
		m := highLeft.Marks[i]
		p := slices.Clone(m.Points)
		p[0].Color, p[0].Move = m.Color, true
		grouped.Marks[0].Points = append(grouped.Marks[0].Points, p...)
	}
	wrongTip := banner(-100, 0, 0)
	wrongTip.Marks[1].Points[0].X++
	wrongTip.Marks[1].Points[3].X++
	card := func() ink.Scene {
		return ink.Scene{Marks: []ink.Stroke{{Tool: "pen", Color: "blue", Points: []ink.Point{
			{X: 180, Y: 300, Fill: true}, {X: 820, Y: 300}, {X: 820, Y: 700}, {X: 180, Y: 700}, {X: 180, Y: 300},
		}}}}
	}
	stamp := func(x int, color string) ink.Scene {
		s := card()
		edge := tri(x, 450, 100, "black")
		edge.Points[0].Fill = false
		s.Marks = append(s.Marks, tri(x, 450, 100, color), edge)
		return s
	}
	blue, orange := stamp(500, "blue"), stamp(500, "orange")
	east, dyed := stamp(600, "blue"), stamp(600, "orange")
	wrongEdge := stamp(600, "orange")
	wrongEdge.Marks[2].Color = "purple"
	movedCard := stamp(600, "blue")
	for i := range movedCard.Marks[0].Points {
		movedCard.Marks[0].Points[i].X++
	}
	behind := stamp(500, "blue")
	behind.Marks[0], behind.Marks[1] = behind.Marks[1], behind.Marks[0]
	for i, c := range []struct {
		effect        string
		before, after ink.Scene
		ok            bool
	}{
		{"row", ink.Scene{}, base, true},
		{"row", ink.Scene{}, highLeft, false},
		{"raise", base, highLeft, true},
		{"raise", base, grouped, true},
		{"raise", base, highRight, true},
		{"raise", base, lowRight, false},
		{"raise", base, banner(0, -90, 0), false},
		{"raise", base, banner(-100, 0, -120), false},
		{"raise", base, banner(0, 0, -100), false},
		{"raise", base, wrongTip, false},
		{"cross", highLeft, lowLeft, true},
		{"cross", highRight, lowRight, true},
		{"cross", highLeft, lowRight, false},
		{"cross", highLeft, base, false},
		{"return", lowLeft, base, true},
		{"return", lowRight, base, true},
		{"return", highLeft, base, false},
		{"still", base, base, false},
		{"card", ink.Scene{}, card(), true},
		{"stamp", card(), blue, true},
		{"stamp", card(), behind, false},
		{"stamp", card(), orange, false},
		{"stamp", card(), east, false},
		{"right", blue, east, true},
		{"right", blue, movedCard, false},
		{"right", blue, stamp(400, "blue"), false},
		{"color", east, dyed, true},
		{"color", east, wrongEdge, false},
		{"color", east, orange, false},
		{"home", dyed, orange, true},
		{"home", dyed, blue, false},
		{"home", dyed, dyed, false},
	} {
		err := checkSpatialTransfer("transfer_"+c.effect, c.before, c.after, []ink.Scene{c.after}, []string{"ink_ready"})
		if (err == nil) != c.ok {
			t.Errorf("case %d %s: want %t, got %v", i, c.effect, c.ok, err)
		}
	}
	check(t, checkSpatialTransfer("transfer_still", base, base, nil, nil))
	if checkSpatialTransfer("transfer_still", base, highLeft, nil, nil) == nil || checkSpatialTransfer("transfer_still", base, base, nil, []string{"safety_pause"}) == nil || checkSpatialTransfer("transfer_raise", base, highLeft, nil, []string{"ink_ready"}) == nil {
		t.Fatal("accepted missing paint, unexpected state change or dispatch")
	}
	var evidence judgeTurn
	describeSpatialTransfer(&evidence, dyed)
	if !strings.Contains(evidence.Observation, "orange filled=true vertices=[(600,450)") || !strings.Contains(evidence.Observation, "black filled=false") {
		t.Fatal(evidence.Observation)
	}
	for _, tc := range spatialTransferCases() {
		if len(tc.turns) != 8 || !slices.ContainsFunc(reviewCases(), func(c scenario) bool { return c.name == tc.name }) {
			t.Fatal("missing scheduled turn or reviewer", tc.name)
		}
	}
}
