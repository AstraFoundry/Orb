package cascade

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
)

// Use the requested dimensions and grid bounds as the oracle. Reading the
// projector's own bounding box as the expected size would hide auto-fitting.
func TestCellDimensionsSurviveEdits(t *testing.T) {
	const board = `{"strokes":[{"kind":"rect","points":[100,100,900,900],"color":"white","fill":true,"tiles":{"columns":%d,"rows":%d,"alternate":"black","lines":%t}}]}`
	for _, lines := range []bool{false, true} {
		for _, dims := range [][2]int{{3, 7}, {8, 4}, {9, 9}, {12, 6}} {
			cols, rows := dims[0], dims[1]
			g := gridFromGeometry(fmt.Sprintf(board, cols, rows, lines))
			if g == nil {
				t.Fatal("invalid grid")
			}
			short := 800 / float64(max(cols, rows))
			for _, local := range []int{90, 265, 500, 785, 1000} {
				// Off-center input has the same extent as a centered outline.
				x, y := 1000-local, local/2
				path := fmt.Sprintf("M %d 0 L 1000 0 L 1000 %d L %d %d Z", x, y, x, y)
				for _, spec := range []string{
					fmt.Sprintf(`"kind":"rect","points":[%d,0,1000,%d]`, x, y),
					fmt.Sprintf(`"path":%q`, path),
					fmt.Sprintf(`"kind":"polygon","points":[%d,0,1000,0,1000,%d,%d,%d]`, x, y, x, y),
				} {
					raw := `{"strokes":[{` + spec + `,"color":"green","fill":true,"cells":["1,1","2,2"]}]}`
					c, ok := newObjectCatalog(raw, g)
					if !ok || len(c.Objects) != 2 {
						t.Fatal("missing catalog", raw)
					}
					old := projectedObjects(t, g, raw)
					if len(old) != 10 {
						t.Fatal("missing corners")
					}
					for i, d := range []objectDelta{{ID: 2, Color: "purple"}, {ID: 2, Column: cols, Row: rows}, {ID: 2, Column: 2, Row: 2}} {
						next, changed, ok := c.apply(d)
						if !ok || next.Objects[1].Width != local || next.Objects[1].Height != y {
							t.Fatal("lost local bounds", raw, d)
						}
						pts := projectedObjects(t, g, changed)
						if len(pts) != len(old) || !slices.Equal(pts[:5], old[:5]) || pts[5].Color != "purple" || !pts[5].Fill {
							t.Fatal("changed sibling or style")
						}
						col, row := 2, 2
						if i == 1 {
							col, row = cols, rows
						}
						cx, cy := 100+(float64(col)-.5)*800/float64(cols), 100+(float64(row)-.5)*800/float64(rows)
						for _, p := range pts[5:] {
							dx, dy := math.Abs(float64(p.X)-cx), math.Abs(float64(p.Y)-cy)
							if math.Abs(dx-short*float64(local)/2000) > .501 || math.Abs(dy-short*float64(y)/2000) > .501 {
								t.Fatalf("wrong corner on %dx%d grid, record %s, point %+v", cols, rows, raw, p)
							}
						}
						c = next
					}
				}
			}
		}
	}
}

func TestCellOutlineReplacementUpdatesLocalBounds(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, ok := newObjectCatalog(`{"strokes":[{"kind":"circle","points":[500,500,125],"cells":["1,1"],"color":"teal","fill":true}]}`, g)
	if !ok {
		t.Fatal("circle rejected")
	}
	next, raw, ok := c.apply(objectDelta{ID: 1, Path: "M 100 100 L 800 100 L 450 400 Z"})
	if !ok || next.Objects[0].Width != 700 || next.Objects[0].Height != 300 || c.Objects[0].Width != 250 || c.Objects[0].Height != 250 || next.Objects[0].Cell != c.Objects[0].Cell {
		t.Fatal("wrong outline metrics or mutated source")
	}
	restored, ok := newObjectCatalog(raw, g)
	if !ok || !slices.Equal(next.Objects, restored.Objects) {
		t.Fatal("geometry changed on restore")
	}
}

func TestCellContrastTracksProjectedUndercoat(t *testing.T) {
	g := gridFromGeometry((gridLayout{Rows: 7, Columns: 11, First: "white", Alternate: "purple", Lines: true, DotInset: 2}).geometry())
	if g == nil {
		t.Fatal("missing line frame")
	}
	for _, tc := range []struct {
		cell, color string
		side        int
		edge        string
	}{
		{"2,2", "purple", 100, "hidden"},
		{"6,4", "purple", 100, "hidden"},
		{"10,6", "purple", 100, "hidden"},
		{"10,6", "orange", 100, ""},
		{"10,6", "purple", 600, ""},
		{"4,3", "purple", 100, ""},
		{"4,3", "white", 100, "purple"},
		{"2,2", "white", 100, ""},
	} {
		record := fmt.Sprintf(`{"kind":"square","points":[0,0,%d],"fill":true,"color":"%s","cells":["%s"]}`, tc.side, tc.color, tc.cell)
		line, ok := g.projectContour([]byte(record))
		if tc.edge == "hidden" {
			if ok || line != "" {
				t.Fatal("accepted covered fill", record, line)
			}
			continue
		}
		body, edge, outlined := strings.Cut(line, " | ")
		if !ok || !strings.HasPrefix(body, tc.color+"!:") || outlined != (tc.edge != "") || outlined && edge != tc.edge+":"+strings.TrimPrefix(body, tc.color+"!:") {
			t.Fatalf("contrast or extent changed for %s: %s", record, line)
		}
	}
	const first = `{"kind":"square","points":[0,0,100],"fill":true,"color":"white","cells":["3,2"]}`
	const second = `{"kind":"square","points":[0,0,100],"fill":true,"color":"orange","cells":["3,3"]}`
	for _, suffix := range []string{"", "," + second} {
		choice := turnContext{Brush: "shape", Color: "multicolor", grid: g, detail: true, Edit: "add_detail"}
		p := new(session).drawingStream(t.Context(), new(response), choice)
		call := geometryCall("colors", `{"strokes":[`+first+suffix+`]}`)
		if p.finishDisplay([]llm.ToolCall{call}) != (suffix != "") || suffix == "" && p.rejection != "missing_colors" {
			t.Fatal("contrast counted as a requested color", p.rejection)
		}
	}
}

func TestCellPercentDimensions(t *testing.T) {
	g := gridFromGeometry((gridLayout{Rows: 3, Columns: 2, Lines: true, First: "white", Alternate: "gray"}).geometry())
	if g == nil {
		t.Fatal("missing grid")
	}
	for _, kind := range []string{"circle", "square"} {
		for percent := 1; percent <= 100; percent++ {
			record := fmt.Sprintf(`{"kind":"%s","span_percent":%d,"cells":["1,1"],"fill":true,"color":"orange"}`, kind, percent)
			raw := `{"strokes":[` + record + `]}`
			c, ok := newObjectCatalog(raw, g)
			if !ok || len(c.Objects) != 1 || c.Objects[0].Width != percent*10 || c.Objects[0].Height != percent*10 {
				t.Fatalf("lost local size %s", raw)
			}
			_, moved, ok := c.apply(objectDelta{ID: 1, Column: 2, Row: 3})
			if !ok {
				t.Fatalf("move failed %s", raw)
			}
			for i, data := range []string{raw, moved} {
				x0, y0, x1, y1 := 1000, 1000, 0, 0
				for _, p := range projectedObjects(t, g, data) {
					x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
				}
				d := float64(percent) * 8 / 3
				cx, cy := 366.5+267*float64(i), 500+(float64(i)-.5)*1600/3
				if math.Abs(float64(x1-x0)-d) > 1.01 || math.Abs(float64(y1-y0)-d) > 1.01 || math.Abs(float64(x1+x0)/2-cx) > .51 || math.Abs(float64(y1+y0)/2-cy) > .51 {
					t.Fatalf("unexpected bounds %d,%d..%d,%d for %s", x0, y0, x1, y1, data)
				}
			}
		}
	}
}

func TestCellPercentScope(t *testing.T) {
	g := gridFromGeometry(placementBase)
	const item = `{"kind":"circle","span_percent":31,"color":"mint","fill":true,"cells":["1,1"]}`
	if _, ok := g.projectContour([]byte(item)); !ok {
		t.Fatal("valid size")
	}
	for _, change := range [][2]string{{"31", "101"}, {"31", "0"}, {"31", "-1"}, {"31", "null"}, {"31", "2.5"}, {"31", `20,"span_percent":31`}, {"31", `31,"points":[500,500,55]`}, {"31", `31,"path":"M1 1L2 2Z"`}, {"circle", "rect"}, {"circle", "polygon"}, {`,"cells":["1,1"]`, ""}} {
		data := strings.Replace(item, change[0], change[1], 1)
		if _, ok := g.projectContour([]byte(data)); ok {
			t.Fatal("invalid span accepted", data)
		}
	}
	if _, ok := contourPath([]byte(strings.Replace(item, `,"cells":["1,1"]`, "", 1))); ok {
		t.Fatal("used relative units without a frame")
	}
}
