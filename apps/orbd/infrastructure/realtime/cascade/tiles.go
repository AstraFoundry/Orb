package cascade

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

const maxTiles = 128
const maxGridLines = 32

func tileSchema() map[string]any {
	count := map[string]any{"type": "integer", "minimum": 1, "maximum": maxTiles}
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"rows", "columns", "alternate"},
		"description": "One filled convex M L L L Z quadrilateral. Default to alternating cells (2 to 128 total), color at top left. For intersecting lines use lines=true with color as background and alternate as line color. Omit bands.",
		"properties": map[string]any{
			"rows": count, "columns": count,
			"lines":     map[string]any{"type": "boolean", "description": "True for an intersection grid. Count horizontal and vertical lines including both boundaries, 2 to 32 each."},
			"dot_inset": map[string]any{"type": "integer", "minimum": 1, "maximum": maxGridLines / 2, "description": "Only for line grids with symmetric reference dots. One-based line number from each edge. Includes the middle line on odd axes. Omit for plain grids."},
			"alternate": map[string]any{"type": "string", "enum": ink.Colors()},
		},
	}
}

type tileGrid struct {
	occupied      map[string]gridMember
	accents       [][]contourPoint // foreground fills on an otherwise uniform field
	rows, columns int
	symbolCount   int  // optional constraint on a new population only
	lines         bool // a uniform background with intersecting lines
	colors        [2]string
	corners       [4]contourPoint // clockwise from the left end of the top edge
}

// Use the same projection for display and read-only cell evidence.
// Rows and columns here start at the top left of the authored grid.
func (g *tileGrid) cellPaint(row, col int) string {
	return g.colors[(row+col)%2]
}

// The same bilinear map locates cell boundaries and later details.
// The caller checks local coordinates before interpolation.
func (g *tileGrid) at(col, row float64) (int, int) {
	u, v := col/float64(g.columns), row/float64(g.rows)
	p := g.corners
	point := p[0].mix(p[1], u).mix(p[3].mix(p[2], u), v)
	return int(math.Round(point.x)), int(math.Round(point.y))
}

// Reject ambiguous references and malformed records even in local history.
func gridFromGeometry(raw string) *tileGrid {
	var batch struct{ Strokes []json.RawMessage }
	if len(raw) > 40<<10 || !llm.DecodeProposal([]byte(raw), &batch, "strokes") || len(batch.Strokes) > maxContours {
		return nil
	}
	var grid *tileGrid
	for _, stroke := range batch.Strokes {
		path, candidate := parseContour(stroke)
		if path == "" || candidate != nil && grid != nil {
			return nil
		}
		if candidate != nil {
			grid = candidate
		}
	}
	if grid == nil {
		return lineFrame(batch.Strokes)
	}
	return grid
}

func clockwiseCell(p [4]contourPoint) bool {
	for i, a := range p {
		if p[(i+1)%4].minus(a).cross(p[(i+2)%4].minus(a)) <= 0 {
			return false
		}
	}
	return true
}

// Like stripeContour, expand a single pattern into bounded local ink.
func tileContour(path, color string, raw json.RawMessage) (string, *tileGrid) {
	type pattern gridLayout
	grid := pattern{First: color}
	if !llm.DecodeProposal(raw, &grid, "rows", "columns", "alternate", "lines", "dot_inset") || !gridLayout(grid).valid() {
		return "", nil
	}
	var p [4]contourPoint
	reader := pathReader(strings.TrimSpace(path))
	for i, op := range "MLLL" {
		if len(reader) == 0 || reader[0] != byte(op) {
			return "", nil
		}
		reader = reader[1:]
		x, okX := reader.number()
		y, okY := reader.number()
		if !okX || !okY {
			return "", nil
		}
		p[i] = contourPoint{x, y}
		reader = pathReader(strings.TrimSpace(string(reader)))
	}
	if reader != "Z" {
		return "", nil
	}
	if !clockwiseCell(p) {
		p[1], p[3] = p[3], p[1]
		if !clockwiseCell(p) {
			return "", nil
		}
	}
	// Normalize the starting corner so winding and the initial move do
	// not change the top-left color or the coordinates of later edits.
	top := 0
	for i := 1; i < 4; i++ {
		y := p[i].y + p[(i+1)%4].y
		best := p[top].y + p[(top+1)%4].y
		if y < best || y == best && p[i].x < p[top].x {
			top = i
		}
	}
	g := &tileGrid{rows: grid.Rows, columns: grid.Columns, lines: grid.Lines}
	for i := range p {
		g.corners[i] = p[(top+i)%4]
	}
	// Round each vertex only once. Even a convex source can collapse
	// a thin cell to a line on the integer display grid.
	stride := g.columns + 1
	vertices := make([]contourPoint, stride*(g.rows+1))
	for i := range vertices {
		x, y := g.at(float64(i%stride), float64(i/stride))
		vertices[i] = contourPoint{float64(x), float64(y)}
	}
	g.colors = [2]string{color, grid.Alternate}
	var out strings.Builder
	for row := range g.rows {
		for col := range g.columns {
			i := row*stride + col
			cell := [4]contourPoint{vertices[i], vertices[i+1], vertices[i+stride+1], vertices[i+stride]}
			if !clockwiseCell(cell) {
				return "", nil
			}
			if grid.Lines {
				continue
			}
			if out.Len() > 0 {
				out.WriteString(" | ")
			}
			out.WriteString(g.cellPaint(row, col) + "!:")
			for j := 0; j <= 4; j++ {
				if j > 0 {
					out.WriteByte(' ')
				}
				v := cell[j%4]
				fmt.Fprintf(&out, "%d,%d", int(v.x), int(v.y))
			}
		}
	}
	if grid.Lines {
		return g.linePattern(grid.DotInset), g
	}
	return out.String(), g
}

// A regular, centered field has no freehand vertices to infer. Reuse the
// existing tile projector and its validation. Custom placement, decoration
// and perspective still use the full contour contract.
type gridLayout struct {
	Rows      int    `json:"rows"`
	Columns   int    `json:"columns"`
	First     string `json:"first"`
	Alternate string `json:"alternate"`
	Lines     bool   `json:"lines,omitempty"`
	DotInset  int    `json:"dot_inset,omitempty"`
}

func (g gridLayout) valid() bool {
	return g.First != g.Alternate && g.validFields()
}

func (g gridLayout) validFields() bool {
	if !slices.Contains(ink.Colors(), g.First) || !slices.Contains(ink.Colors(), g.Alternate) {
		return false
	}
	if g.Lines {
		return min(g.Rows, g.Columns) >= 2 && max(g.Rows, g.Columns) <= maxGridLines &&
			g.DotInset >= 0 && g.DotInset <= min(g.Rows, g.Columns)/2
	}
	return g.DotInset == 0 && g.Rows >= 1 && g.Columns >= 1 && g.Columns <= maxTiles/g.Rows && g.Columns*g.Rows >= 2
}

func gridLayoutSchema() map[string]any {
	spec := tileSchema()
	spec["description"] = "Centered rectangular grid. For alternating cells use first for top left and a distinct alternate, at most 128 cells. For a uniform background with crossing lines use lines=true. Choose DIFFERENT contrasting colors for first (background) and alternate (lines). Omit for custom positioning, labels or perspective."
	spec["required"] = []string{"rows", "columns", "first", "alternate"}
	props := spec["properties"].(map[string]any)
	props["first"] = map[string]any{"type": "string", "enum": ink.Colors(), "description": "Background for lines, or the top-left cell."}
	props["alternate"].(map[string]any)["description"] = "Contrasting line or neighboring cell color. Must differ from first."
	return spec
}

func decodeGridFields(raw []byte) (gridLayout, bool) {
	type fields gridLayout
	var f fields
	ok := llm.DecodeProposal(raw, &f, "rows", "columns", "first", "alternate", "lines", "dot_inset")
	return gridLayout(f), ok && gridLayout(f).validFields()
}

func (layout *gridLayout) UnmarshalJSON(raw []byte) error {
	g, ok := decodeGridFields(raw)
	if !ok || g.First == g.Alternate {
		return fmt.Errorf("invalid grid layout")
	}
	*layout = g
	return nil
}

func (layout gridLayout) geometry() string {
	// Keep equal-scale cells and fit the longer edge within 80% of
	// the existing 1000-unit square projection.
	scale := 400.0 / float64(max(layout.Rows, layout.Columns))
	left := 500 - int(math.Round(float64(layout.Columns)*scale))
	top := 500 - int(math.Round(float64(layout.Rows)*scale))
	right, bottom := 1000-left, 1000-top
	path := fmt.Sprintf("M %d %d L %d %d L %d %d L %d %d Z", left, top, right, top, right, bottom, left, bottom)
	pattern := map[string]any{"rows": layout.Rows, "columns": layout.Columns, "alternate": layout.Alternate}
	if layout.Lines {
		pattern["lines"] = true
		if layout.DotInset > 0 {
			pattern["dot_inset"] = layout.DotInset
		}
	}
	data, _ := json.Marshal(map[string]any{"strokes": []any{map[string]any{
		"color": layout.First, "fill": true, "path": path, "tiles": pattern,
	}}})
	return string(data)
}

// As with Skydive's separate shape and ink representations, keep the
// compact design for later edits. Orb's cell centers are the intersections,
// so a later symbol uses exactly the same transform as the crossing lines.
func (g *tileGrid) linePattern(inset int) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s!:", g.colors[0])
	for i := range 5 {
		if i != 0 {
			out.WriteByte(' ')
		}
		p := g.corners[i%4]
		fmt.Fprintf(&out, "%d,%d", int(math.Round(p.x)), int(math.Round(p.y)))
	}
	line := func(c0, r0, c1, r1 float64) {
		x0, y0 := g.at(c0, r0)
		x1, y1 := g.at(c1, r1)
		fmt.Fprintf(&out, " | %s:%d,%d %d,%d", g.colors[1], x0, y0, x1, y1)
	}
	lastCol, lastRow := float64(g.columns)-.5, float64(g.rows)-.5
	for i := range g.rows {
		v := float64(i) + .5
		line(.5, v, lastCol, v)
	}
	for i := range g.columns {
		u := float64(i) + .5
		line(u, .5, u, lastRow)
	}
	if inset > 0 {
		for _, row := range referenceLines(g.rows, inset) {
			for _, col := range referenceLines(g.columns, inset) {
				fmt.Fprintf(&out, " | %s!:", g.colors[1])
				var boundary []contourPoint
				for i := range 17 {
					if i > 0 {
						out.WriteByte(' ')
					}
					angle := float64(i%16) * math.Pi / 8
					x, y := g.at(col+.14*math.Cos(angle), row+.14*math.Sin(angle))
					boundary = append(boundary, contourPoint{float64(x), float64(y)})
					fmt.Fprintf(&out, "%d,%d", x, y)
				}
				g.accents = append(g.accents, boundary)
			}
		}
	}
	return out.String()
}

func referenceLines(count, inset int) []float64 {
	edge := float64(inset) - .5
	lines := []float64{edge}
	if count%2 == 1 {
		lines = append(lines, float64(count)/2)
	}
	return append(lines, float64(count)-edge)
}
