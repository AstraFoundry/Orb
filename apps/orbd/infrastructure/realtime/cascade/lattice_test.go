package cascade

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func latticeRecords(xs, ys []int) []json.RawMessage {
	var records []json.RawMessage
	line := func(x0, y0, x1, y1 int) {
		// Reverse alternate lines to avoid relying on pen direction.
		if len(records)%2 == 0 {
			x0, y0, x1, y1 = x1, y1, x0, y0
		}
		records = append(records, json.RawMessage(fmt.Sprintf(`{"kind":"line","points":[%d,%d,%d,%d],"color":"blue","fill":false}`, x0, y0, x1, y1)))
	}
	for _, x := range xs {
		line(x, ys[0], x, ys[len(ys)-1])
	}
	for _, y := range ys {
		line(xs[0], y, xs[len(xs)-1], y)
	}
	return records
}

func TestLineFrameRoundedIntersections(t *testing.T) {
	axis := func(n, lo, hi int) []int {
		points := make([]int, n)
		for i := range points {
			points[i] = lo + (2*i*(hi-lo)+n-1)/(2*(n-1))
		}
		return points
	}
	for _, axes := range []struct{ xs, ys []int }{
		{axis(7, 111, 891), axis(4, 150, 610)},
		{axis(3, 100, 900), axis(2, 100, 700)},
		{axis(32, 0, 1000), axis(32, 0, 900)},
		{axis(5, 0, 18), []int{100, 104, 109, 113, 118}}, // Opposite half-unit rounding on each axis.
	} {
		records := latticeRecords(axes.xs, axes.ys)
		slices.Reverse(records)
		raw, err := json.Marshal(contourBatch{Strokes: records})
		if err != nil {
			t.Fatal(err)
		}
		g := gridFromGeometry(string(raw))
		if g == nil || !g.lines || g.rows != len(axes.ys) || g.columns != len(axes.xs) || g.colors != [2]string{"", "blue"} {
			t.Fatalf("missing frame or invented background for %+v", axes)
		}
		for i, x := range axes.xs {
			for j, y := range axes.ys {
				gotX, gotY := g.at(float64(i)+0.5, float64(j)+0.5)
				if gotX != x || gotY != y {
					t.Fatalf("intersection %d,%d landed at %d,%d, want %d,%d", i, j, gotX, gotY, x, y)
				}
			}
		}
	}
}

func TestLineFramePlacementMatchesPaintedLines(t *testing.T) {
	records := latticeRecords([]int{150, 350, 550, 750}, []int{110, 260, 410})
	records = append([]json.RawMessage{json.RawMessage(`{"kind":"rect","points":[80,50,900,550],"fill":true,"color":"white"}`)}, records...)
	records = append(records, json.RawMessage(`{"kind":"circle","points":[50,700,23],"fill":true,"color":"red"}`))
	raw, err := json.Marshal(contourBatch{Strokes: records})
	if err != nil {
		t.Fatal(err)
	}
	g := gridFromGeometry(string(raw))
	if g == nil || g.colors != [2]string{"white", "blue"} {
		t.Fatal("lost frame or actual underlay")
	}
	base := projectedObjects(t, nil, string(raw))
	// Read the last vertical and first horizontal line from the painted base.
	wantX, wantY := base[5+3*2].X, base[5+4*2].Y
	box := projectedObjects(t, g, `{"strokes":[{"row":1,"symbols":"   ★","color":"green"}]}`)
	if len(box) != 2 || box[0].X+box[1].X != 2*wantX || box[0].Y+box[1].Y != 2*wantY {
		t.Fatal("symbol missed the painted crossing")
	}
	mark := projectedObjects(t, g, `{"strokes":[{"kind":"circle","points":[500,500,180],"fill":true,"color":"white","cells":["4,1"]}]}`)
	if len(mark)%2 != 0 || !mark[0].Fill || mark[len(mark)/2].Fill || mark[len(mark)/2].Color != "blue" {
		t.Fatal("lost contrasting outline on a matching fill")
	}
	for i, point := range mark[:len(mark)/2] {
		other := mark[i+len(mark)/2]
		if point.X != other.X || point.Y != other.Y {
			t.Fatal("outline shifted off the original mark")
		}
	}
}

func TestLineFrameRejectsAmbiguousGeometry(t *testing.T) {
	xs, ys := []int{100, 300, 500, 700}, []int{150, 350, 550}
	records := latticeRecords(xs, ys)
	box := json.RawMessage(`{"kind":"rect","points":[40,40,950,950],"color":"white","fill":true}`)
	replace := func(raw string) []json.RawMessage {
		out := slices.Clone(records)
		out[0] = json.RawMessage(raw)
		return out
	}
	many := make([]int, 33)
	for i := range many {
		many[i] = i * 20
	}
	for name, bad := range map[string][]json.RawMessage{
		"box only":          append([]json.RawMessage{box}, latticeRecords(xs[:2], ys[:2])...),
		"one family":        latticeRecords(many[:7], ys)[:7],
		"too many columns":  latticeRecords(many, ys),
		"duplicate":         append(slices.Clone(records), records[0]),
		"missing outer":     records[1:],
		"missing interior":  latticeRecords([]int{100, 300, 700}, ys),
		"irregular":         latticeRecords(xs, []int{150, 351, 550}),
		"short line":        replace(`{"kind":"line","points":[100,150,100,549],"color":"blue","fill":false}`),
		"diagonal":          replace(`{"kind":"line","points":[100,150,101,550],"color":"blue","fill":false}`),
		"two frames":        append(slices.Clone(records), latticeRecords([]int{40, 60, 80}, []int{10, 30, 50})...),
		"freehand":          replace(`{"path":"M100 150 L100 550","fill":false,"color":"blue"}`),
		"unknown operation": replace(`{"kind":"line","points":[100,150,100,550],"fill":false,"color":"blue","op":"clear"}`),
		"duplicate key":     replace(`{"kind":"line","kind":"line","points":[100,150,100,550],"fill":false,"color":"blue"}`),
		"null coordinate":   replace(`{"kind":"line","points":[100,null,100,550],"fill":false,"color":"blue"}`),
		"hidden":            append(slices.Clone(records), box),
		"no contrast":       append([]json.RawMessage{json.RawMessage(strings.Replace(string(box), "white", "blue", 1))}, records...),
	} {
		t.Run(name, func(t *testing.T) {
			if g := lineFrame(bad); g != nil {
				t.Fatalf("inferred a %dx%d placement frame", g.rows, g.columns)
			}
		})
	}
}

func TestLineFrameSurvivesStyleEdit(t *testing.T) {
	records := latticeRecords([]int{120, 240, 360, 480}, []int{180, 300, 420})
	records = append(records, json.RawMessage(`{"kind":"circle","points":[820,750,35],"color":"purple","fill":true}`))
	raw, err := json.Marshal(contourBatch{Strokes: records})
	if err != nil {
		t.Fatal(err)
	}
	c, ok := newObjectCatalog(string(raw), nil)
	if !ok || gridFromGeometry(string(raw)) == nil {
		t.Fatal("missing original frame")
	}
	next, changed, ok := c.apply(objectDelta{ID: 1, Color: "green"})
	if !ok {
		t.Fatal("style edit failed")
	}
	g := gridFromGeometry(changed)
	if g == nil || g.columns != 4 || g.rows != 3 {
		t.Fatal("style edit lost the inferred frame")
	}
	x, y := g.at(2.5, 1.5)
	if x != 360 || y != 300 {
		t.Fatal("changed crossing", x, y)
	}
	restored, ok := newObjectCatalog(changed, nil)
	if !ok || !slices.Equal(next.Objects, restored.Objects) {
		t.Fatal("lost primitive identity")
	}
	x, y = next.Objects[0].X+15, next.Objects[0].Y
	_, moved, ok := next.apply(objectDelta{ID: 1, X: &x, Y: &y})
	if !ok || gridFromGeometry(moved) != nil {
		t.Fatal("stale crossing frame after moving a line")
	}
}
