package cascade

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/runenames"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

// Follow the shape identity model used by tldraw and ADR 051. Identity is
// local to one confirmed layer. Neither a cell nor a stacking index is an
// identity. Only a receipt can publish the next immutable catalog.
type objectCatalog struct {
	Columns int         `json:"columns,omitempty"`
	Rows    int         `json:"rows,omitempty"`
	Objects []inkObject `json:"objects"`
	grid    *tileGrid
}

type inkObject struct {
	ID                  int    `json:"id"`
	Kind                string `json:"kind,omitempty"`
	Color               string `json:"color,omitempty"`
	Symbol              string `json:"symbol,omitempty"`
	Name                string `json:"unicode_name,omitempty"`
	Cell                string `json:"cell,omitempty"`
	Column              int    `json:"column,omitempty"`
	Row                 int    `json:"row,omitempty"`
	RowFromBottom       int    `json:"row_from_bottom,omitempty"`
	X                   int    `json:"x,omitempty"`
	Y                   int    `json:"y,omitempty"`
	Width               int    `json:"width,omitempty"`
	Height              int    `json:"height,omitempty"`
	Fill                bool   `json:"fill,omitempty"`
	path                string
	primitivePointsJSON string // original free shape until its path changes
}

// Symbol variants have their own Unicode identity. As with Skydive's
// separate style metadata, represent paint independently so a contrast
// adjustment cannot silently change a member's role in the model input.
type symbolPaint struct {
	Color string `json:"color"`
}

func (o inkObject) MarshalJSON() ([]byte, error) {
	type item inkObject
	var paint *symbolPaint
	if o.Symbol != "" {
		paint = &symbolPaint{Color: o.Color}
		o.Color = ""
	}
	return json.Marshal(struct {
		item
		Paint *symbolPaint `json:"paint,omitempty"`
	}{item(o), paint})
}

type objectDelta struct {
	UndoPrevious bool   `json:"undo_previous,omitempty"`
	ScalePercent int    `json:"scale_percent,omitempty"`
	ID           int    `json:"id"`
	Delete       bool   `json:"delete,omitempty"`
	Symbol       string `json:"symbol,omitempty"`
	Color        string `json:"color,omitempty"`
	Cell         string `json:"cell,omitempty"`
	Column       int    `json:"column,omitempty"`
	Row          int    `json:"row,omitempty"`
	X            *int   `json:"x,omitempty"`
	Y            *int   `json:"y,omitempty"`
	ToID         int    `json:"to_id,omitempty"`
	Relation     string `json:"relation,omitempty"`
	Shift        string `json:"shift,omitempty"`
	Distance     int    `json:"distance,omitempty"`
	Gap          int    `json:"gap,omitempty"`
	Path         string `json:"path,omitempty"`
}

// A symbol represents one occupant. Multiple paths may jointly depict a
// figure in one cell, so only symbol records have exclusive occupancy.
func validSymbolOccupancy(data []json.RawMessage) bool {
	_, ok := symbolOccupancy(data)
	return ok
}

func symbolOccupancy(data []json.RawMessage) (int, bool) {
	occupied := make(map[[2]int]bool)
	for _, raw := range data {
		var rec struct {
			Row     int
			Symbols string
		}
		if json.Unmarshal(raw, &rec) != nil {
			return 0, false
		}
		for col, glyph := range []rune(rec.Symbols) {
			if glyph == ' ' {
				continue
			}
			key := [2]int{col, rec.Row}
			if occupied[key] {
				return 0, false
			}
			occupied[key] = true
		}
	}
	return len(occupied), true
}

// Ordinal alphabetic columns extend past the first 26. Named rows count
// from the bottom. Numeric placement rows follow the display projection.
func cellName(column, fromBottom int) string {
	name := strconv.Itoa(fromBottom)
	for column > 0 {
		column--
		name = string(rune('a'+column%26)) + name
		column /= 26
	}
	return name
}

func (o *inkObject) place(g *tileGrid, column, row int) bool {
	if g == nil || column < 1 || row < 1 || column > g.columns || row > g.rows {
		return false
	}
	o.Column, o.Row, o.RowFromBottom = column, row, g.rows+1-row
	o.Cell = cellName(column, o.RowFromBottom)
	return true
}

func (c *objectCatalog) byCell(cell string) (int, bool) {
	if cell == "" {
		return 0, false
	}
	id := 0
	for _, o := range c.Objects {
		if strings.EqualFold(cell, o.Cell) {
			if id != 0 {
				return 0, false
			}
			id = o.ID
		}
	}
	return id, id != 0
}

func newObjectCatalog(raw string, grid *tileGrid) (*objectCatalog, bool) {
	var batch contourBatch
	if len(raw) > 40<<10 || !llm.DecodeProposal([]byte(raw), &batch, "strokes") || len(batch.Strokes) == 0 || len(batch.Strokes) > maxContours || !validSymbolOccupancy(batch.Strokes) {
		return nil, false
	}
	c := &objectCatalog{grid: grid}
	if grid != nil {
		c.Columns, c.Rows = grid.columns, grid.rows
	}
	add := func(o inkObject) {
		o.ID = len(c.Objects) + 1
		c.Objects = append(c.Objects, o)
	}
	for _, record := range batch.Strokes {
		// Never flatten a patterned base into editable foreground parts.
		var s struct {
			Row     int
			Symbols string
			shapeSpec
			Cells []string
		}
		if !llm.DecodeProposal(record, &s, "row", "symbols", "color", "path", "kind", "points", "span_percent", "fill", "cells") {
			return nil, false
		}
		line, ok := grid.projectContour(record)
		if !ok {
			return nil, false
		}
		o := inkObject{Color: s.Color}
		if s.Symbols == "" {
			o.path, ok = s.outline()
			if !ok {
				return nil, false
			}
			o.Fill = *s.Fill
			if s.Kind != nil {
				o.Kind = *s.Kind
				if len(s.Cells) == 0 {
					// Keep the typed primitive across style-only edits. In
					// particular, a flattened path cannot prove a grid frame.
					points, err := json.Marshal(s.Points)
					if err != nil {
						return nil, false
					}
					o.primitivePointsJSON = string(points)
				}
			}
		}
		switch {
		case s.Symbols != "":
			for col, r := range []rune(s.Symbols) {
				if r == ' ' {
					continue
				}
				o.Symbol, o.Name = string(r), runenames.Name(r)
				if !o.place(grid, col+1, s.Row) {
					return nil, false
				}
				add(o)
			}
		case len(s.Cells) > 0:
			if !o.measureOutline(true) {
				return nil, false
			}
			for _, cell := range s.Cells {
				var col, row int
				if _, err := fmt.Sscanf(cell, "%d,%d", &col, &row); err != nil || !o.place(grid, col, row) {
					return nil, false
				}
				add(o)
			}
		default:
			if !o.measure(line) {
				return nil, false
			}
			add(o)
		}
		if len(c.Objects) > maxTiles {
			return nil, false
		}
	}
	return c, true
}

// A grid member retains its local dimensions, independent of how many
// positions the record occupies. Only its address specifies a center.
func (o *inkObject) measureOutline(local bool) bool {
	raw, _ := json.Marshal(map[string]any{"path": o.path, "color": o.Color, "fill": o.Fill})
	line, ok := contourPath(raw)
	if !ok || !o.measure(line) {
		return false
	}
	if local {
		o.X, o.Y = 0, 0
	}
	return true
}

// Bounds come from the validated renderer samples, including curve extrema
// and disconnected parts. Private paths are never serialized to the selector.
func (o *inkObject) measure(line string) bool {
	scene, _, err := (ink.Scene{}).Apply(ink.Update{ID: "bounds", Tool: "pen", Phase: "ready", Path: line})
	if err != nil || len(scene.Marks) != 1 {
		return false
	}
	x0, y0, x1, y1 := 1000, 1000, 0, 0
	for _, p := range scene.Marks[0].Points {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	o.X, o.Y, o.Width, o.Height = (x0+x1)/2, (y0+y1)/2, x1-x0, y1-y0
	return true
}

// A redraw can retire the old shape while retaining its occupied region.
// A change of projection requires a new placement in the new frame.
type layerBounds struct {
	CenterX int `json:"center_x"`
	CenterY int `json:"center_y"`
	Width   int `json:"width"`
	Height  int `json:"height"`
}

func (p *canvasPlan) boundsFor(square bool) *layerBounds {
	if p == nil || p.square != square || p.brush == "text" {
		return nil
	}
	line := p.projected
	if line == "" {
		var points struct{ Points []string }
		if llm.DecodeProposal([]byte(p.contours), &points, "points") {
			line = strings.Join(points.Points, " ")
		} else if paths, ok := contours(p.contours, true, 0); ok {
			line = strings.Join(paths, " | ")
		}
	}
	var shape inkObject
	if !shape.measure(line) {
		return nil
	}
	return &layerBounds{shape.X, shape.Y, shape.Width, shape.Height}
}

func (c *objectCatalog) applyDelta(d objectDelta) (*objectCatalog, string, string) {
	i := slices.IndexFunc(c.Objects, func(o inkObject) bool { return o.ID == d.ID })
	if i < 0 {
		return nil, "", invalidReference
	}
	next := *c
	next.Objects = slices.Clone(c.Objects)
	if d.Delete {
		if len(c.Objects) == 1 || d != (objectDelta{ID: d.ID, Delete: true}) {
			return nil, "", invalidRemoval
		}
		next.Objects = slices.Delete(next.Objects, i, i+1)
	} else {
		o := &next.Objects[i]
		if d.Color != "" {
			if !slices.Contains(ink.Colors(), d.Color) {
				return nil, "", invalidStyle
			}
			o.Color = d.Color
		}
		if d.Symbol != "" {
			if o.Symbol == "" || utf8.RuneCountInString(d.Symbol) != 1 || d.Symbol == " " {
				return nil, "", invalidGeometry
			}
			glyph, _ := utf8.DecodeRuneInString(d.Symbol)
			o.Symbol, o.Name = d.Symbol, runenames.Name(glyph)
		}
		if d.Path != "" {
			if o.Symbol != "" || len(d.Path) > 2048 {
				return nil, "", invalidGeometry
			}
			o.path, o.Kind, o.primitivePointsJSON = d.Path, "", ""
			if !o.measureOutline(o.Cell != "") {
				return nil, "", invalidGeometry
			}
		}
		if d.ScalePercent != 0 {
			if o.Cell != "" || d.Path != "" || d.ScalePercent < 1 || d.ScalePercent > 1000 || d.ScalePercent == 100 ||
				!o.transform(o.X, o.Y, float64(d.ScalePercent)/100) || !o.measureOutline(false) {
				return nil, "", invalidGeometry
			}
		}
		if !c.position(o, d) {
			return nil, "", invalidPosition
		}
		if *o == c.Objects[i] {
			return nil, "", noChange
		}
		if o.Symbol != "" {
			for _, other := range c.Objects {
				if other.ID != o.ID && other.Symbol != "" && other.Cell == o.Cell {
					return nil, "", targetOccupied
				}
			}
		}
	}
	raw, ok := next.geometry()
	if !ok {
		return nil, "", invalidGeometry
	}
	return &next, raw, ""
}

// Keep the original stacking order. Repack only adjacent compatible records
// so projecting an untouched object produces the same points in the same order.
func (c *objectCatalog) geometry() (string, bool) {
	var batch contourBatch
	for i := 0; i < len(c.Objects); {
		o := c.Objects[i]
		i++
		record := map[string]any{"color": o.Color}
		if o.Symbol != "" {
			row := []rune(strings.Repeat(" ", c.Columns))
			row[o.Column-1], _ = utf8.DecodeRuneInString(o.Symbol)
			for i < len(c.Objects) {
				n := c.Objects[i]
				if n.Symbol == "" || n.Row != o.Row || n.Color != o.Color || n.Column <= c.Objects[i-1].Column {
					break
				}
				row[n.Column-1], _ = utf8.DecodeRuneInString(n.Symbol)
				i++
			}
			record["row"], record["symbols"] = o.Row, string(row)
		} else if o.primitivePointsJSON != "" {
			record["kind"], record["points"], record["fill"] = o.Kind, json.RawMessage(o.primitivePointsJSON), o.Fill
		} else {
			record["path"], record["fill"] = o.path, o.Fill
			if o.Cell != "" {
				cells := []string{fmt.Sprintf("%d,%d", o.Column, o.Row)}
				for i < len(c.Objects) {
					n := c.Objects[i]
					if n.Cell == "" || n.path != o.path || n.Color != o.Color || n.Fill != o.Fill {
						break
					}
					cell := fmt.Sprintf("%d,%d", n.Column, n.Row)
					if slices.Contains(cells, cell) {
						break
					}
					cells = append(cells, cell)
					i++
				}
				record["cells"] = cells
			}
		}
		raw, _ := json.Marshal(record)
		batch.Strokes = append(batch.Strokes, raw)
	}
	data, err := json.Marshal(batch)
	if err != nil || len(data) > 40<<10 || !validSymbolOccupancy(batch.Strokes) {
		return "", false
	}
	raw := string(data)
	paths, ok := c.grid.contours(raw, true, 0)
	if !ok {
		return "", false
	}
	_, _, err = (ink.Scene{}).Apply(ink.Update{ID: "revision", Tool: "pen", Phase: "ready", Path: strings.Join(paths, " | ")})
	return raw, err == nil
}
