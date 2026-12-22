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

func tileSchema() map[string]any {
	count := map[string]any{"type": "integer", "minimum": 1, "maximum": maxTiles}
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"rows", "columns", "alternate"},
		"description": "Alternate two colors across rows and columns. Use one filled convex M L L L Z quadrilateral for the whole grid. Set color for the top-left cell and alternate to a different color. Use 2 to 128 cells total. Omit bands.",
		"properties": map[string]any{
			"rows": count, "columns": count,
			"alternate": map[string]any{"type": "string", "enum": ink.Colors()},
		},
	}
}

type tileGrid struct {
	rows, columns int
	symbolCount   int // optional constraint on a new population only
	colors        [2]string
	corners       [4]contourPoint // clockwise from the left end of the top edge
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
	var grid struct {
		Rows, Columns int
		Alternate     string
	}
	if !llm.DecodeProposal(raw, &grid, "rows", "columns", "alternate") ||
		grid.Rows < 1 || grid.Columns < 1 || grid.Rows > maxTiles/grid.Columns || grid.Rows*grid.Columns < 2 ||
		grid.Alternate == color || !slices.Contains(ink.Colors(), grid.Alternate) {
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
	g := &tileGrid{rows: grid.Rows, columns: grid.Columns}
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
			if out.Len() > 0 {
				out.WriteString(" | ")
			}
			out.WriteString(g.colors[(row+col)%2] + "!:")
			for j := 0; j <= 4; j++ {
				if j > 0 {
					out.WriteByte(' ')
				}
				v := cell[j%4]
				fmt.Fprintf(&out, "%d,%d", int(v.x), int(v.y))
			}
		}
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
}

func gridLayoutSchema() map[string]any {
	spec := tileSchema()
	spec["description"] = "For an empty, centered rectangular grid with alternating colors only. Specify dimensions, top-left color first and distinct alternate. Omit for custom position, labels, perspective or non-grid artwork."
	spec["required"] = []string{"rows", "columns", "first", "alternate"}
	props := spec["properties"].(map[string]any)
	props["first"] = props["alternate"]
	return spec
}

func (layout *gridLayout) UnmarshalJSON(raw []byte) error {
	type fields gridLayout
	var f fields
	if !llm.DecodeProposal(raw, &f, "rows", "columns", "first", "alternate") || f.Rows < 1 || f.Columns < 1 || f.Columns > maxTiles/f.Rows || f.Columns*f.Rows < 2 || f.First == f.Alternate || !slices.Contains(ink.Colors(), f.First) || !slices.Contains(ink.Colors(), f.Alternate) {
		return fmt.Errorf("invalid grid layout")
	}
	*layout = gridLayout(f)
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
	data, _ := json.Marshal(map[string]any{"strokes": []any{map[string]any{
		"color": layout.First, "fill": true, "path": path, "tiles": map[string]any{"rows": layout.Rows, "columns": layout.Columns, "alternate": layout.Alternate},
	}}})
	return string(data)
}
