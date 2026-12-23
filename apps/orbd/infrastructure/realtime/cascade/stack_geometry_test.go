package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// A coincident coordinate never identifies an object. Verify the retained
// stack and the projected strokes through edits, reveal and re-encoding.
func TestStackGeometryIdentity(t *testing.T) {
	g := gridFromGeometry(placementBase)
	const one = `{"color":"blue","row":1,"symbols":" ☁ "}`
	const two = `{"color":"red","row":1,"symbols":" ☀ "}`
	for _, top := range []string{two, strings.Replace(two, "red", "blue", 1), one} {
		raw := `{"strokes":[` + one + "," + top
		c, ok := newObjectCatalog(raw+"]}", g)
		if !ok || len(c.Objects) != 2 || c.Objects[0].ID == c.Objects[1].ID {
			t.Fatalf("missing members for %s", top)
		}
		preview, ok := g.contours(raw+",", false, 1)
		final, done := g.contours(raw+"]}", true, 0)
		if !ok || !done || len(preview) != 1 || len(final) != 2 || preview[0] != final[1] {
			t.Fatal("streaming lost paint order")
		}
		if _, ok := c.byCell("B2"); ok {
			t.Fatal("ambiguous source accepted")
		}
		original := slices.Clone(c.Objects)
		encoded, ok := c.geometry()
		if !ok || !slices.Equal(projectedObjects(t, g, raw+"]}"), projectedObjects(t, g, encoded)) {
			t.Fatal("round trip changed projection")
		}
		edited, viewed, issue := c.applyDelta(objectDelta{ID: original[0].ID, Color: "purple"})
		if issue != "" || !slices.Equal(c.Objects, original) || edited.Objects[1] != original[1] {
			t.Fatal("underlay edit changed its neighbor or the previous frame", issue)
		}
		points := projectedObjects(t, g, viewed)
		if len(points) != 4 || points[0].Color != "purple" || points[2].Color != original[1].Color || points[0].X != points[2].X || points[0].Y != points[2].Y {
			t.Fatal("incorrect projected stack", points)
		}
		revealed, viewed, issue := edited.applyDelta(objectDelta{ID: original[1].ID, Cell: "c1"})
		if issue != "" || !edited.translationsTo(revealed) || revealed.Objects[0] != edited.Objects[0] || revealed.Objects[1].ID != original[1].ID {
			t.Fatal("reveal moved another member", issue)
		}
		if id, ok := revealed.byCell("b2"); !ok || id != original[0].ID {
			t.Fatal("lower member was lost")
		}
		moved := projectedObjects(t, g, viewed)
		if len(moved) != 4 || !slices.Equal(moved[:2], points[:2]) || moved[2].X == points[2].X || moved[2].Y == points[2].Y {
			t.Fatal("unexpected geometry after reveal")
		}
	}
}

func TestStackGeometryCustomPath(t *testing.T) {
	g := gridFromGeometry(placementBase)
	const path = `{"strokes":[{"cells":["1,1","1,1"],"color":"teal","fill":true,"path":"M 10 10 L 950 10 L 950 650 Z"}]}`
	c, ok := newObjectCatalog(path, g)
	if !ok || len(c.Objects) != 2 || c.Objects[0].ID == c.Objects[1].ID {
		t.Fatal("lost independent instances")
	}
	raw, ok := c.geometry()
	if !ok || !slices.Equal(projectedObjects(t, g, path), projectedObjects(t, g, raw)) {
		t.Fatal("repeated path did not survive projection")
	}
	next, raw, issue := c.applyDelta(objectDelta{ID: 1, Color: "mint"})
	if issue != "" || next.Objects[1] != c.Objects[1] || next.Objects[0].Color != "mint" {
		t.Fatal("first path did not change independently", issue)
	}
	raised, ok := newObjectCatalog(raw, g)
	if !ok || !slices.Equal(raised.Objects, next.Objects) {
		t.Fatal("serialization exchanged identical members")
	}
}

func TestStackGeometryPopulationBound(t *testing.T) {
	g := gridFromGeometry(placementBase)
	const symbol = `{"row":1,"symbols":"★  ","color":"gray"}`
	// More instances than positions, all in a single tile.
	n := g.rows*g.columns + 1
	raw := `{"strokes":[` + strings.Repeat(symbol+",", n-1) + symbol + "]}"
	g.symbolCount = n
	if p, ok := g.contours(raw, true, 0); !ok || len(p) != n {
		t.Fatal("population reduced to unique addresses")
	}
	for _, bad := range []int{n - 1, n + 1} {
		g.symbolCount = bad
		if _, ok := g.contours(raw, true, 0); ok {
			t.Fatal("incorrect count accepted", bad)
		}
	}
	g.symbolCount = 0
	record := json.RawMessage(`{"cells":["1,1"],"kind":"line","points":[1,1,100,100],"fill":false,"color":"gray"}`)
	records := slices.Repeat([]json.RawMessage{record}, maxTiles)
	if issue := g.checkMembers(records); issue != "" {
		t.Fatal(issue)
	}
	if issue := g.checkMembers(append(records, record)); issue != "placement_count" {
		t.Fatal("member limit bypassed", issue)
	}
}

func TestStackGeometryCrossLayer(t *testing.T) {
	s := new(session)
	add := func(key string, plan *canvasPlan, raw string) {
		r := &response{drawing: plan, nextInk: key, contours: raw}
		s.recordCanvas(r, readyAck(key, 0))
	}
	add("base", &canvasPlan{square: true}, placementBase)
	frame := s.canvas.Committed
	for i, color := range []string{"blue", "orange", "mint"} {
		add([]string{"back", "middle", "front"}[i], &canvasPlan{square: true, baseLayer: 1, placement: frame}, `{"strokes":[{"row":2,"symbols":" ★ ","color":"`+color+`"}]}`)
	}
	type part struct {
		Layer, ID int
		Color     string
	}
	read := func(skip *canvasPlan) []part {
		data, err := json.Marshal(s.canvas.gridMembers(1, frame, skip))
		if err != nil {
			t.Fatal(err)
		}
		var observed map[string]struct {
			part
			Below []part
		}
		if err := json.Unmarshal(data, &observed); err != nil {
			t.Fatal(err)
		}
		at := observed["2,2"]
		return append(at.Below, at.part)
	}
	want := []part{{2, 1, "blue"}, {3, 1, "orange"}, {4, 1, "mint"}}
	if got := read(nil); !slices.Equal(got, want) {
		t.Fatalf("missing depth %v", got)
	}
	if got := read(s.canvas.Layers[2].plan); !slices.Equal(got, []part{want[0], want[2]}) {
		t.Fatalf("excluded wrong version %v", got)
	}
	if got := read(nil); !slices.Equal(got, want) {
		t.Fatal("observation altered committed layers")
	}
}
