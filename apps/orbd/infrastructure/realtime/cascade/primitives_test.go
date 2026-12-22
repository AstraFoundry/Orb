package cascade

import (
	"encoding/json"
	"math"
	"slices"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

func TestPrimitiveCoordinatesRejectMissingOrCoercedNumbers(t *testing.T) {
	var points primitivePoints
	if err := json.Unmarshal([]byte("[0,1000,25]"), &points); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"null", "[]", "[1,2]", "[1,2,null]", "[1,2,3.5]", "[1,2,false]",
		"[1,2,\"3\"]", "[1,2,[]]", "[1,2,9223372036854775808]",
	} {
		if json.Unmarshal([]byte(bad), &points) == nil || !slices.Equal(points, []int{0, 1000, 25}) {
			t.Errorf("accepted %s or changed the previous coordinates", bad)
		}
	}
}

func TestPrimitiveRejectsDegenerateOrOutOfBoundsGeometry(t *testing.T) {
	for _, bad := range []struct {
		kind string
		args []int
		fill bool
	}{
		{"unknown", []int{1, 2, 3}, false},
		{"rect", []int{1, 2, 1, 3}, true},
		{"rect", []int{1, 2, 4, 1}, false},
		{"rect", []int{0, 0, 4, 1001}, true},
		{"circle", nil, true},
		{"circle", []int{0, 0, 0}, true},
		{"circle", []int{90, 90, 50, 20}, false},
		{"circle", []int{49, 500, 50}, true},
		{"circle", []int{500, 951, 50}, false},
		{"circle", []int{500, 500, math.MaxInt}, false},
		{"line", []int{1, 2, 3, 4}, true},
		{"line", []int{1, 2, 1, 2}, false},
		{"line", []int{1, 2, 3, 4, 5, 6}, false},
		{"polyline", []int{1, 2, 1, 2, 1, 2}, false},
		{"polyline", []int{1, 2, 3, 4, 5}, false},
		{"polyline", []int{1, 2, 3, 4, 5, 6}, true},
		{"polyline", []int{1, 2, 3, 4, 5, math.MinInt}, false},
		{"arc", []int{500, 500, 100, 0, 360}, true},
		{"arc", []int{500, 500, 100, 360, 0}, false},
		{"arc", []int{500, 500, 100, 42, 42}, false},
		{"arc", []int{500, 500, 0, 0, 90}, false},
		{"arc", []int{500, 500, 100, -1, 90}, false},
		{"arc", []int{500, 500, 100, 90, 361}, false},
		{"arc", []int{500, 500, 100, math.MaxInt, 90}, false},
		{"arc", []int{500, 500, 1, 0, 1}, false},     // Invisible after rounding.
		{"arc", []int{0, 0, 1, 91, 92}, false},       // Outside before rounding.
		{"arc", []int{500, 10, 11, 240, 300}, false}, // Endpoints fit, top does not.
		{"arc", []int{990, 500, 11, 330, 30}, false}, // Wrapped sweep leaves the canvas.
	} {
		if path, ok := primitivePath(bad.kind, bad.args, bad.fill); ok || path != "" {
			t.Errorf("projected %+v to %q", bad, path)
		}
	}
}

func primitiveSamples(t *testing.T, kind string, args []int, fill bool) []ink.Point {
	t.Helper()
	path, ok := primitivePath(kind, args, fill)
	if !ok || len(path) > 2048 {
		t.Fatalf("invalid %s path for %v", kind, args)
	}
	line, ok := flattenContour(pathReader(path), "teal", fill)
	if !ok {
		t.Fatalf("unprojectable path %s", path)
	}
	raw, err := json.Marshal(map[string]any{"kind": kind, "points": args, "fill": fill, "color": "teal"})
	if err != nil {
		t.Fatal(err)
	}
	if projected, ok := contourPath(raw); !ok || projected != line {
		t.Fatalf("wire geometry and retained contour differ for %s", raw)
	}
	scene, _, err := (ink.Scene{}).Apply(ink.Update{ID: "primitive", Tool: "pen", Phase: "ready", Square: true, Path: line})
	if err != nil {
		t.Fatal(err)
	}
	pts := scene.Marks[0].Points
	if pts[0].Color != "teal" || pts[0].Fill != fill {
		t.Fatalf("lost stroke style %+v", pts[0])
	}
	return pts
}

func TestPrimitiveRoundShapes(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		args   []int
		fill   bool
		bounds [4]int
	}{
		{"circle", []int{500, 500, 500}, true, [4]int{0, 0, 1000, 1000}},
		{"circle", []int{999, 1, 1}, false, [4]int{998, 0, 1000, 2}},
		{"arc", []int{500, 500, 500, 0, 360}, false, [4]int{0, 0, 1000, 1000}},
		{"arc", []int{0, 0, 1000, 0, 90}, false, [4]int{0, 0, 1000, 1000}},
		{"arc", []int{0, 500, 500, 270, 90}, false, [4]int{0, 0, 500, 1000}},
		{"arc", []int{500, 500, 200, 330, 30}, false, [4]int{673, 400, 700, 600}},
		{"arc", []int{500, 500, 200, 30, 330}, false, [4]int{300, 300, 673, 700}},
	} {
		pts := primitiveSamples(t, tc.kind, tc.args, tc.fill)
		cx, cy, r := tc.args[0], tc.args[1], tc.args[2]
		x0, y0, x1, y1 := 1000, 1000, 0, 0
		for i, p := range pts {
			if math.Abs(math.Hypot(float64(p.X-cx), float64(p.Y-cy))-float64(r)) > math.Sqrt2/2 {
				t.Fatalf("sample %+v outside rounding tolerance for %+v", p, tc)
			}
			if i > 0 && (pts[i-1].X-cx)*(p.Y-cy) < (pts[i-1].Y-cy)*(p.X-cx) {
				t.Fatalf("reversed sweep for %+v", tc)
			}
			x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
		}
		if got := [4]int{x0, y0, x1, y1}; got != tc.bounds {
			t.Fatalf("wrong extent %v for %+v", got, tc)
		}
	}
}

func TestPrimitiveEdgesAndPolylineBudget(t *testing.T) {
	rect := primitiveSamples(t, "rect", []int{0, 10, 1000, 40}, true)
	want := []ink.Point{{X: 0, Y: 10, Color: "teal", Fill: true}, {X: 1000, Y: 10}, {X: 1000, Y: 40}, {X: 0, Y: 40}, {X: 0, Y: 10}}
	if !slices.Equal(rect, want) {
		t.Fatalf("incorrect rectangle %+v", rect)
	}
	edge := primitiveSamples(t, "line", []int{1000, 1000, 0, 0}, false)
	joined := primitiveSamples(t, "polyline", []int{1000, 1000, 1000, 1000, 0, 0}, false)
	if len(edge) != 2 || edge[0].X != 1000 || edge[0].Y != 1000 || edge[1].X != 0 || edge[1].Y != 0 || !slices.Equal(edge, joined) {
		t.Fatalf("incorrect endpoints %+v, %+v", edge, joined)
	}
	var values []int
	for i := range 128 {
		values = append(values, 1000, 1000-i)
	}
	if got := primitiveSamples(t, "polyline", values, false); len(got) != 128 || got[127].Y != 873 {
		t.Fatal("truncated valid polyline")
	}
	if _, ok := primitivePath("polyline", append(values, 0, 0), false); ok {
		t.Fatal("exceeded polyline budget")
	}
}

func TestPrimitiveCellProjectionPreservesScale(t *testing.T) {
	const record = `{"kind":"circle","points":[500,500,400],"fill":true,"color":"red","cells":["3,3"]}`
	const raw = `{"strokes":[` + record + `]}`
	const tall = `{"strokes":[{"kind":"rect","points":[0,0,100,200],"fill":true,"color":"white","tiles":{"rows":5,"columns":5,"alternate":"black","lines":true}}]}`
	const wide = `{"strokes":[{"kind":"rect","points":[0,0,200,100],"fill":true,"color":"white","tiles":{"rows":5,"columns":5,"alternate":"black"}}]}`
	const rotated = `{"strokes":[{"path":"M 200 100 L 280 160 L 160 320 L 80 260 Z","fill":true,"color":"white","tiles":{"rows":5,"columns":5,"alternate":"black"}}]}`
	for _, base := range []string{tall, wide, rotated} {
		g := gridFromGeometry(base)
		if g == nil {
			t.Fatal("invalid base")
		}
		c, ok := newObjectCatalog(raw, g)
		if !ok {
			t.Fatal("no retained shape")
		}
		before := projectedObjects(t, g, raw)
		_, moved, ok := c.apply(objectDelta{ID: 1, Shift: "right", Distance: 1})
		if !ok {
			t.Fatal("could not move retained shape")
		}
		for i, pts := range [][]ink.Point{before, projectedObjects(t, g, moved)} {
			cx, cy := g.at(2.5+float64(i), 2.5)
			for _, point := range pts {
				// All three grids have cells with sides of 20 and 40.
				if math.Abs(math.Hypot(float64(point.X-cx), float64(point.Y-cy))-8) > 1 {
					t.Fatalf("warped cell shape at %d,%d: %+v", cx, cy, point)
				}
			}
		}
	}
}

func TestPrimitiveRejectsCollapsedGridProjection(t *testing.T) {
	const small = `{"strokes":[{"kind":"rect","points":[0,0,6,6],"fill":true,"color":"white","tiles":{"rows":5,"columns":5,"alternate":"black","lines":true}}]}`
	const normal = `{"strokes":[{"kind":"rect","points":[0,0,500,500],"fill":true,"color":"white","tiles":{"rows":5,"columns":5,"alternate":"black","lines":true}}]}`
	for _, tc := range []struct{ base, mark string }{
		{small, `{"kind":"circle","points":[500,500,400],"fill":true,"color":"red","cells":["3,3"]}`},
		{small, `{"kind":"line","points":[5,0,5,100],"fill":false,"color":"red","cells":["1,1","3,3"]}`},
		{normal, `{"kind":"rect","points":[1,10,2,900],"fill":true,"color":"red","cells":["3,3"]}`},
		{normal, `{"path":"M 0 0 L 900 900 M 1 1 L 2 2","fill":false,"color":"red","cells":["3,3"]}`},
	} {
		g := gridFromGeometry(tc.base)
		if g == nil {
			t.Fatal("invalid base")
		}
		if path, ok := g.projectContour([]byte(tc.mark)); ok || path != "" {
			t.Fatalf("accepted collapsed geometry %s", tc.mark)
		}
	}
}

func TestPrimitiveRecolorPreservesGap(t *testing.T) {
	const raw = `{"strokes":[{"kind":"line","points":[100,230,500,230],"color":"red","fill":false},{"kind":"rect","points":[540,130,660,300],"color":"red","fill":true}]}`
	s := new(session)
	p := &canvasPlan{brush: "shape", width: 3, Color: "red", square: true}
	s.recordCanvas(&response{nextInk: "base", contours: raw, drawing: p}, readyAck("base", 0))
	r := new(response)
	s.active = r
	choice := s.prepareCanvas(r, turnContext{Mode: "ink", Color: "blue", Edit: "recolor", Layer: 1, Connected: true}, "Only change the color to blue.")
	if r.previous == nil {
		t.Fatal("missing source layer")
	}
	args, ok := r.previous.recolored(choice.Color)
	stream := s.drawingStream(t.Context(), r, choice)
	calls := []llm.ToolCall{geometryCall("change", args)}
	if !ok || !stream.finishDisplay(calls) {
		t.Fatal("rejected recolor")
	}
	var packet inkPacket
	if err := json.Unmarshal([]byte(calls[0].Arguments), &packet); err != nil {
		t.Fatal(err)
	}
	scene, _, err := (ink.Scene{}).Apply(packet.Ink)
	if err != nil || len(scene.Marks) != 1 || scene.Marks[0].Width != p.width || !scene.Marks[0].Square {
		t.Fatalf("lost source projection or width: %v", err)
	}
	want := projectedObjects(t, nil, raw)
	for i := range want {
		if want[i].Color == "red" {
			want[i].Color = "blue"
		}
	}
	if got := scene.Marks[0].Points; !slices.Equal(got, want) {
		t.Fatalf("recolor changed geometry %+v", got)
	}
}

func TestPrimitivePolygonClosureAndWinding(t *testing.T) {
	for _, vertices := range [][]int{
		{0, 0, 1000, 250, 350, 1000},
		{80, 500, 250, 50, 700, 120, 950, 650, 210, 880},
		{80, 10, 910, 10, 910, 320, 420, 320, 420, 890, 80, 890}, // Concave.
	} {
		reversed := make([]int, 0, len(vertices))
		for i := len(vertices) - 2; i >= 0; i -= 2 {
			reversed = append(reversed, vertices[i], vertices[i+1])
		}
		for _, v := range [][]int{vertices, reversed} {
			closed := slices.Concat(v, v[:2])
			filled := primitiveSamples(t, "polygon", v, true)
			if len(filled) != len(closed)/2 {
				t.Fatalf("bad closure %+v", filled)
			}
			for i, p := range filled {
				if p.X != closed[i*2] || p.Y != closed[i*2+1] || p.Move {
					t.Fatalf("lost vertex or winding %+v", filled)
				}
			}
			for _, kind := range []string{"polygon", "polyline"} {
				got := primitiveSamples(t, kind, closed, true)
				if !slices.Equal(got, filled) {
					t.Fatalf("different geometry for %s", kind)
				}
			}
			filled[0].Fill = false
			if got := primitiveSamples(t, "polygon", v, false); !slices.Equal(got, filled) {
				t.Fatal("open polygon outline")
			}
			if _, ok := primitivePath("polyline", v, true); ok {
				t.Fatal("invented a closing edge on an open polyline")
			}
		}
	}
}

func TestPrimitivePolygonRejectsNonSimpleBoundaries(t *testing.T) {
	for name, vertices := range map[string][]int{
		"short":             {10, 20, 40, 60},
		"odd":               {10, 20, 40, 60, 80, 50, 90},
		"off canvas":        {0, 0, 900, 0, 1001, 120},
		"negative":          {0, 0, 900, -1, 20, 120},
		"no area":           {0, 0, 30, 50, 60, 100},
		"empty edge":        {0, 0, 50, 0, 50, 0, 50, 50},
		"backtrack":         {0, 0, 100, 0, 50, 0, 50, 100, 0, 100},
		"closing overlap":   {40, 0, 90, 0, 90, 80, 0, 80, 0, 0, 70, 0},
		"interior crossing": {0, 0, 100, 80, 20, 90, 80, 0},
		"closing crossing":  {0, 0, 100, 0, 0, 90, 80, 80},
		"tangent":           {0, 0, 90, 0, 90, 60, 45, 0, 0, 60},
		"touch at vertex":   {0, 0, 50, 50, 100, 0, 100, 100, 50, 50, 0, 100},
		"overlapping edges": {0, 0, 100, 0, 100, 100, 25, 100, 25, 0, 70, 0, 70, 50, 0, 50},
		"double close":      {0, 0, 50, 0, 50, 50, 0, 0, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			for _, fill := range []bool{false, true} {
				if path, ok := primitivePath("polygon", vertices, fill); ok || path != "" {
					t.Fatalf("invalid polygon %s", path)
				}
			}
			if path, ok := primitivePath("polyline", slices.Concat(vertices, vertices[:2]), true); ok || path != "" {
				t.Fatalf("invalid fill %s", path)
			}
		})
	}
	// An unfilled polyline can still trace an open crossing.
	primitiveSamples(t, "polyline", []int{20, 20, 80, 80, 20, 80, 80, 20}, false)
}

func TestPrimitivePolygonBudget(t *testing.T) {
	var points []int
	for i := range 126 {
		points = append(points, 5*i, 50)
	}
	points = append(points, 625, 100, 0, 100)
	if got := primitiveSamples(t, "polygon", points, true); len(got) != 129 {
		t.Fatal("discarded valid intermediate vertices")
	}
	if _, ok := primitivePath("polygon", append(points, 0, 80), true); ok {
		t.Fatal("polygon exceeded coordinate budget")
	}
}
