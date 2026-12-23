package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/ink"
)

// Compare projected geometry as well as the private model of the edit.
// A correctly named target is insufficient if a neighbor moved or vanished.
func projectedObjects(t *testing.T, grid *tileGrid, raw string) []ink.Point {
	t.Helper()
	paths, ok := grid.contours(raw, true, 0)
	if !ok {
		t.Fatal("invalid output geometry")
	}
	s, _, err := (ink.Scene{}).Apply(ink.Update{ID: "check", Tool: "pen", Phase: "ready", Path: strings.Join(paths, " | ")})
	if err != nil {
		t.Fatal(err)
	}
	return s.Marks[0].Points
}

const iconLayout = `{"strokes":[{"color":"red","row":1,"symbols":"☀ ♥"},{"color":"blue","row":2,"symbols":"★☂ "}]}`

func TestObjectGeometryRevisions(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, ok := newObjectCatalog(iconLayout, g)
	if !ok || len(c.Objects) != 4 {
		t.Fatal("missing grid objects")
	}
	id, ok := c.byCell("B1")
	if !ok || id != 4 || c.Objects[3].Row != 2 || c.Objects[3].RowFromBottom != 1 {
		t.Fatal("incorrect column or vertical origin")
	}
	before := projectedObjects(t, g, iconLayout)
	original := slices.Clone(c.Objects)
	for _, d := range []objectDelta{{ID: id, Cell: "b2"}, {ID: id, Color: "green"}, {ID: id, Symbol: "☃"}} {
		next, raw, ok := c.apply(d)
		if !ok || len(next.Objects) != 4 {
			t.Fatal("rejected valid edit", d)
		}
		after := projectedObjects(t, g, raw)
		if len(after) != 8 || !slices.Equal(after[:6], before[:6]) || !slices.Equal(next.Objects[:3], original[:3]) {
			t.Fatal("neighbor changed or duplicate left behind")
		}
		x, y := g.at(1.5, .5)
		if after[6].X+after[7].X != 2*x || after[6].Y+after[7].Y != 2*y || next.Objects[3].Cell != "b2" || next.Objects[3].ID != id {
			t.Fatal("moved to wrong cell or lost identity")
		}
		if d.Color != "" && after[6].Color != d.Color || d.Symbol != "" && (after[6].Glyph != d.Symbol || after[6].Color != "green") {
			t.Fatal("wrong projected style")
		}
		if !slices.Equal(c.Objects, original) {
			t.Fatal("previous revision mutated")
		}
		c = next
		original = slices.Clone(c.Objects)
	}
	deleted, raw, ok := c.apply(objectDelta{ID: 2, Delete: true})
	if !ok || len(deleted.Objects) != 3 || len(projectedObjects(t, g, raw)) != 6 || !slices.Equal(deleted.Objects[1:], c.Objects[2:]) {
		t.Fatal("deletion renumbered or removed another object")
	}
	if _, _, ok := deleted.apply(objectDelta{ID: 2, Color: "red"}); ok {
		t.Fatal("stale identity was reassigned")
	}
	right, _, ok := deleted.apply(objectDelta{ID: id, ToID: 3, Relation: "right", Gap: 1})
	if !ok || right.Objects[2].Cell != "c1" {
		t.Fatal("relative move ignored gap or used array index")
	}
}

func TestObjectGeometryRejectsConflicts(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, ok := newObjectCatalog(iconLayout, g)
	if !ok {
		t.Fatal("invalid fixture")
	}
	original := slices.Clone(c.Objects)
	x, y := 100, 200
	for _, d := range []objectDelta{
		{ID: 0, Delete: true}, {ID: 1}, {ID: 1, Color: "red"}, {ID: 1, Delete: true, Cell: "b2"},
		{ID: 1, Symbol: " "}, {ID: 1, Symbol: "bad"}, {ID: 1, Symbol: "A"}, {ID: 1, Symbol: "★♥"},
		{ID: 1, Color: "unknown"}, {ID: 1, Path: "M 50 20 L 0 90"}, {ID: 1, Cell: "a1"},
		{ID: 1, Cell: "a3"}, {ID: 1, Cell: "b02"}, {ID: 1, Cell: "c1", Row: 2, Column: 3}, {ID: 1, Cell: "c1", X: &x, Y: &y},
		{ID: 1, Row: 1}, {ID: 1, Row: 2, Column: -1}, {ID: 1, Row: 3, Column: 1}, {ID: 1, X: &x, Y: &y},
		{ID: 1, ToID: 1, Relation: "right"}, {ID: 1, ToID: 2, Relation: "center"}, {ID: 1, ToID: 3, Relation: "below"},
		{ID: 1, ToID: 4, Relation: "right", Gap: -1}, {ID: 1, ToID: 4, Relation: "other"},
	} {
		if next, raw, ok := c.apply(d); ok || next != nil || raw != "" {
			t.Error("accepted invalid delta", d)
		}
	}
	if !slices.Equal(c.Objects, original) {
		t.Fatal("failed proposal mutated source")
	}
	const one = `{"color":"blue","row":1,"symbols":" ☁ "}`
	const two = `{"color":"red","row":1,"symbols":" ☀ "}`
	raw := `{"strokes":[` + one + "," + two
	if _, ok := newObjectCatalog(raw+"]}", g); ok {
		t.Fatal("two occupants in one cell")
	}
	if _, ok := g.contours(raw+",", false, 1); ok {
		t.Fatal("preview duplicated an earlier cell")
	}
	if _, ok := g.contours(raw+"]}", true, 0); ok {
		t.Fatal("commit duplicated an earlier cell")
	}
	if cellName(27, 5) != "aa5" || cellName(52, 1) != "az1" {
		t.Fatal("column addressing assumes a fixed grid")
	}
}

func TestObjectGeometryCellPath(t *testing.T) {
	g := gridFromGeometry(placementBase)
	raw := `{"strokes":[{"cells":["1,1","2,1","3,2"],"color":"blue","fill":true,"path":"M 0 0 L 20 30 L 50 0 Z"}]}`
	c, ok := newObjectCatalog(raw, g)
	if !ok || len(c.Objects) != 3 {
		t.Fatal("repeated paths not independently addressable")
	}
	before := projectedObjects(t, g, raw)
	next, raw, ok := c.apply(objectDelta{ID: 2, Row: 2, Column: 1, Color: "red"})
	if !ok || next.Objects[1].Cell != "a1" {
		t.Fatal("cell path did not move")
	}
	after := projectedObjects(t, g, raw)
	if len(after) != len(before) || !slices.Equal(before[:4], after[:4]) || !slices.Equal(before[8:], after[8:]) || after[4].Color != "red" || after[4].Y <= before[4].Y {
		t.Fatal("cell path changed another placement")
	}
	next, _, ok = next.apply(objectDelta{ID: 2, Cell: "a2"})
	if !ok {
		t.Fatal("multiple paths should compose")
	}
	if _, ok := next.byCell("a2"); ok {
		t.Fatal("ambiguous cell selected a path")
	}
}

func TestObjectGeometryContours(t *testing.T) {
	raw := `{"strokes":[{"color":"red","fill":true,"path":"M 200 300 A 100 100 0 1 0 400 300 A 100 100 0 1 0 200 300 Z"},{"color":"green","fill":false,"path":"M 500 400 Q 550 500 601 400 L 601 599"}]}`
	c, ok := newObjectCatalog(raw, nil)
	if !ok || len(c.Objects) != 2 {
		t.Fatal("missing contours")
	}
	visible, _ := json.Marshal(c)
	if strings.Contains(string(visible), "path") || strings.Contains(string(visible), "M 200") {
		t.Fatal("selector received raw paths")
	}
	before := projectedObjects(t, nil, raw)
	for _, p := range []struct {
		relation  string
		gap, x, y int
	}{
		{"above", 10, 550, 290}, {"below", 10, 550, 709}, {"left", 15, 385, 499}, {"right", 15, 716, 499}, {"center", 0, 550, 499},
	} {
		next, raw, ok := c.apply(objectDelta{ID: 1, ToID: 2, Relation: p.relation, Gap: p.gap})
		if !ok || next.Objects[0].X != p.x || next.Objects[0].Y != p.y {
			t.Fatal("wrong relation", p)
		}
		after := projectedObjects(t, nil, raw)
		if len(after) != len(before) {
			t.Fatal("curve resampled")
		}
		move := true
		for i, v := range before {
			if v.Move {
				move = false
			}
			if move {
				v.X += p.x - 300
				v.Y += p.y - 300
			}
			if v != after[i] {
				t.Fatalf("%s point %d changed: %v versus %v", p.relation, i, v, after[i])
			}
		}
	}
	x, y := 500, 700
	next, _, ok := c.apply(objectDelta{ID: 2, Path: "M 10 10 L 30 50", X: &x, Y: &y})
	if !ok || next.Objects[1].Width != 20 || next.Objects[1].Height != 40 || next.Objects[1].Y != 700 || next.Objects[0] != c.Objects[0] {
		t.Fatal("replacement shape did not move as a unit")
	}
	x = 0
	for _, d := range []objectDelta{{ID: 1, X: &x, Y: &y}, {ID: 2, Cell: "a1"}, {ID: 1, Path: "bad"}, {ID: 2, Path: "M 10 20 L 1001 10"}, {ID: 2, Symbol: "☀"}} {
		if _, _, ok := c.apply(d); ok {
			t.Error("unsafe contour accepted", d)
		}
	}
}

func TestQuotedCell(t *testing.T) {
	for _, tc := range []struct {
		text, cell string
		match      bool
	}{
		{"AA10", "a1", false}, {"A10", "A1", false}, {"CA1", "a1", false}, {"task9", "k9", false},
		{"a1b", "a1", false}, {"1a2", "a2", false}, {"A1", "A", false}, {"A1", "1", false},
		{"00", "", false}, {"A01", "A01", false}, {"a1+", "a1+", false}, {"K2", "K2", false},
		{"(AA10),B5", "aa10", true}, {"b3→C4", "c4", true}, {"Aa10 A1.", "a1", true},
		{"把C1移到D2。", "c1", true}, {"把C1移到D2。", "d2", true},
	} {
		if got := quotedCell(tc.text, tc.cell); got != tc.match {
			t.Errorf("quotedCell(%q,%q)=%t", tc.text, tc.cell, got)
		}
	}
}

func TestLayerPlacementAfterRedesign(t *testing.T) {
	original := &canvasPlan{contours: `{"points":["40,200","330,700","100,500","40,200"]}`}
	want := layerBounds{CenterX: 185, CenterY: 450, Width: 290, Height: 500}
	if got := original.boundsFor(false); got == nil || *got != want {
		t.Fatalf("wrong freehand placement %v", got)
	}
	if original.boundsFor(true) != nil {
		t.Fatal("region crossed coordinate frames")
	}
	original.contours = `{"strokes":[{"color":"blue","fill":false,"path":"M 40 200 L 330 700"}]}`
	if got := original.boundsFor(false); got == nil || *got != want {
		t.Fatalf("wrong contour placement %v", got)
	}
	original.projected = "200,200 300,400"
	if got := original.boundsFor(false); got == nil || *got != (layerBounds{250, 300, 100, 200}) {
		t.Fatalf("expected absolute projection %v", got)
	}
}

// Geometry checks that only need a binary verdict use the same typed
// validator as the planner. Diagnostics are checked separately.
func (c *objectCatalog) apply(d objectDelta) (*objectCatalog, string, bool) {
	next, raw, issue := c.applyDelta(d)
	return next, raw, issue == ""
}

func (c *objectCatalog) corrected(d objectDelta, recovery *objectRecovery) (*objectCatalog, string, objectChange, bool) {
	next, raw, change, issue := c.correctDelta(d, recovery)
	return next, raw, change, issue == ""
}
