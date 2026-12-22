package cascade

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

const tileStroke = `{"color":"black","fill":true,"path":"M100 100 L901 100 L901 899 L100 899 Z","tiles":{"rows":8,"columns":8,"alternate":"white"}}`

func TestTileContourCommitsOneMark(t *testing.T) {
	// A single compact record can fill a grid and leave room for later details.
	for _, rows := range []int{8, 16} {
		raw := tileStroke
		if rows == 16 {
			raw = strings.Replace(raw, `"rows":8`, `"rows":16`, 1)
		}
		call := llm.ToolCall{Name: realtime.AnnotateScreen, ID: "a", Arguments: `{"strokes":[` + raw + `]}`}
		s := inkStream{display: (turnContext{Color: "multicolor"}).displayStyle(), connected: true}
		calls := []llm.ToolCall{call}
		if !s.finish(calls) || s.contours != call.Arguments {
			t.Fatal("grid failed final geometry validation")
		}
		var packet inkPacket
		if err := json.Unmarshal([]byte(calls[0].Arguments), &packet); err != nil {
			t.Fatal(err)
		}
		scene, _, err := (ink.Scene{}).Apply(packet.Ink)
		if err != nil || len(scene.Marks) != 1 || len(scene.Marks[0].Points) != 5*8*rows {
			t.Fatal("lost cells", err)
		}
		points := scene.Marks[0].Points
		for i := 0; i < len(points); i += 5 {
			cell := points[i : i+5]
			r, c := i/40, (i/5)%8
			if !cell[0].Fill || cell[0].Move != (i > 0) || cell[0].Color != []string{"black", "white"}[(r+c)%2] ||
				cell[0].X != cell[4].X || cell[0].Y != cell[4].Y || cell[0].X >= cell[2].X || cell[0].Y >= cell[2].Y {
				t.Fatal("missing or malformed cell", r, c)
			}
			if c > 0 && points[i-4].X != cell[0].X || r > 0 && points[i-38].Y != cell[0].Y {
				t.Fatal("gap between cells", r, c)
			}
		}
		first, last := points[0], points[len(points)-3]
		if first.X != 100 || first.Y != 100 || last.X != 901 || last.Y != 899 {
			t.Fatal("coverage", first, last)
		}
	}
}

func TestTileContourPreviewMatchesCommit(t *testing.T) {
	reversed := strings.Replace(tileStroke, "M100 100 L901 100 L901 899 L100 899 Z", "M901 899 L901 100 L100 100 L100 899 Z", 1)
	paths, ok := contours(`{"strokes":[`+reversed+`,{`, false, 0)
	final, valid := contours(`{"strokes":[`+tileStroke+`]}`, true, 0)
	if !ok || !valid || len(paths) != 1 || paths[0] != final[0] {
		t.Fatal("orientation changed geometry or color order")
	}
}

func TestTileContourRejectsInvalidGeometry(t *testing.T) {
	for _, tc := range [][2]string{
		{`"rows":8`, `"rows":0`}, {`"rows":8`, `"rows":17`}, {`"rows":8`, `"rows":1,"rows":8`},
		{`"columns":8`, `"columns":9223372036854775807`}, {`"columns":8`, `"columns":-1`},
		{`"columns":8`, `"columns":2.5`}, {`"columns":8`, `"columns":8,"op":"click"`},
		{`"alternate":"white"`, `"alternate":"black"`}, {"white", "unknown"}, {`"alternate":"white"`, `"alternate":null`},
		{"true", "false"}, {`"tiles":`, `"bands":["red","blue"],"tiles":`},
		{"L901 100", "L101 895"}, {"L901 100", "L100 899"}, {"L901 100", "Q901 100"},
		{"L100 899 Z", "Z"}, {" Z", ""}, {" Z", " Z M5 4 L5 7 Z"}, {"901", "101"}, {"899", "1001"},
	} {
		raw := strings.ReplaceAll(tileStroke, tc[0], tc[1])
		if _, ok := contourPath([]byte(raw)); ok {
			t.Errorf("accepted invalid tiles %s", raw)
		}
	}
}

func TestTileGridFromPerspectiveGeometry(t *testing.T) {
	const border = `{"color":"brown","fill":true,"path":"M 190 350 L 820 350 L 912 738 L 88 738 Z"}`
	const face = `{"color":"white","fill":true,"path":"M 190 365 L 810 365 L 890 725 L 110 725 Z","tiles":{"rows":8,"columns":8,"alternate":"black"}}`
	raw := `{"strokes":[` + border + `,` + face + `]}`
	grid := gridFromGeometry(raw)
	if grid == nil || grid.rows != 8 || grid.columns != 8 {
		t.Fatal("lost the perspective grid")
	}
	for _, tc := range []struct {
		col, row     float64
		wantX, wantY int
	}{{0, 0, 190, 365}, {8, 0, 810, 365}, {8, 8, 890, 725}, {0, 8, 110, 725}, {4, 4, 500, 545}, {0.5, 0.5, 224, 388}} {
		if x, y := grid.at(tc.col, tc.row); x != tc.wantX || y != tc.wantY {
			t.Errorf("at(%g,%g) = %d,%d", tc.col, tc.row, x, y)
		}
	}
	path, ok := contourPath([]byte(face))
	if !ok {
		t.Fatal("failed to expand a convex grid")
	}
	scene, _, err := (ink.Scene{}).Apply(ink.Update{ID: "grid", Tool: "pen", Phase: "ready", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	for i, point := range scene.Marks[0].Points {
		corner := [5][2]int{{0, 0}, {1, 0}, {1, 1}, {0, 1}, {0, 0}}[i%5]
		x, y := grid.at(float64(i/5%8+corner[0]), float64(i/40+corner[1]))
		if point.X != x || point.Y != y {
			t.Fatal("a rounded boundary diverged from the placement grid")
		}
	}
	for _, bad := range []string{
		strings.Replace(raw, border, face, 1),
		strings.Replace(raw, face, border, 1),
		strings.Replace(raw, border, "{}", 1),
		strings.Replace(raw, "L 810 365 L 890 725", "L 890 725 L 810 365", 1),
		strings.Replace(raw, "L 810 365", "L 500 590", 1),
		strings.Replace(raw, "L 890 725", "L 460 545", 1),
		strings.Replace(raw, "L 890 725", "L 1020 725", 1),
	} {
		if gridFromGeometry(bad) != nil {
			t.Errorf("accepted an ambiguous or invalid grid %s", bad)
		}
	}
}

func TestLineGridBoundsAndPlacement(t *testing.T) {
	for _, schema := range []map[string]any{tileSchema(), gridLayoutSchema()} {
		props := schema["properties"].(map[string]any)
		if props["lines"] == nil || props["dot_inset"] == nil {
			t.Fatal("model cannot describe a line grid")
		}
	}
	const layout = `{"rows":11,"columns":17,"lines":true,"first":"white","alternate":"black","dot_inset":3}`
	for _, bad := range []string{
		strings.Replace(layout, "11", "1", 1), strings.Replace(layout, "17", "33", 1),
		strings.Replace(layout, "true", "false", 1), strings.Replace(layout, ":3}", ":6}", 1),
		strings.Replace(layout, "true", "true,\"lines\":false", 1), strings.Replace(layout, "black", "white", 1),
	} {
		var g gridLayout
		if json.Unmarshal([]byte(bad), &g) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	var g gridLayout
	if err := json.Unmarshal([]byte(layout), &g); err != nil {
		t.Fatal(err)
	}
	raw := g.geometry()
	grid := gridFromGeometry(raw)
	if grid == nil {
		t.Fatal("missing placement grid")
	}
	points := projectedObjects(t, nil, raw)
	if len(points) != 5+2*(11+17)+9*17 {
		t.Fatalf("unexpected grid point count %d", len(points))
	}
	// The same symbol placement that centers chess pieces in cells
	// must place pieces on intersections at both edges and in the middle.
	for _, pos := range [][2]int{{1, 1}, {9, 6}, {17, 11}} {
		c, r := pos[0], pos[1]
		data, _ := json.Marshal(map[string]any{"strokes": []any{map[string]any{"row": r, "color": "red", "symbols": strings.Repeat(" ", c-1) + "●" + strings.Repeat(" ", 17-c)}}})
		box := projectedObjects(t, grid, string(data))
		if len(box) != 2 || box[0].X+box[1].X != 2*points[5+2*(11+c-1)].X || box[0].Y+box[1].Y != 2*points[5+2*(r-1)].Y {
			t.Fatal("symbol missed intersection", c, r)
		}
	}
}

func TestDisconnectedGridPath(t *testing.T) {
	// An ordinary provider path can also contain both sets of lines.
	var path strings.Builder
	for i := range 19 {
		n := 50 + i*50
		fmt.Fprintf(&path, "M50 %dL950 %dM%d 50L%d 950", n, n, n, n)
	}
	draw := func(geometry string) (string, bool) {
		return contourPath([]byte(`{"color":"black","fill":false,"path":"` + geometry + `"}`))
	}
	line, ok := draw(path.String())
	if !ok || strings.Count(line, " | ") != 37 {
		t.Fatal("lost pen lifts")
	}
	if _, ok := draw(strings.Repeat("M1 1L2 2", maxContours+1)); ok {
		t.Fatal("subpath limit exceeded")
	}
}
