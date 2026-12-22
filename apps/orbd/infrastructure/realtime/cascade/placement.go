package cascade

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Only an unambiguous, committed tiling supplies a coordinate system. The
// provider chooses placements, never a host key or a coordinate transform.
func (g *tileGrid) placementTool(tool realtime.Tool) realtime.Tool {
	stroke := tool.Parameters["properties"].(map[string]any)["strokes"].(map[string]any)["items"].(map[string]any)
	stroke["required"] = []string{"color"}
	props := stroke["properties"].(map[string]any)
	delete(props, "tiles")
	delete(props, "bands")
	delete(props, "horizontal")
	props["row"] = map[string]any{"type": "integer", "minimum": 1, "maximum": g.rows, "description": "One-based row from the top. Required with symbols."}
	props["symbols"] = map[string]any{"type": "string", "minLength": g.columns, "maxLength": g.columns, "description": fmt.Sprintf("A complete row of exactly %d Unicode symbols from left to right, one per cell. Use an ASCII space for a blank. Use the actual symbol of each item. Omit cells, fill and path.", g.columns)}
	props["cells"] = map[string]any{
		"type": "array", "minItems": 1, "maxItems": g.rows * g.columns,
		"items":       map[string]any{"type": "string", "maxLength": 7},
		"description": fmt.Sprintf("For custom paths only. List of one-based column,row strings. Columns 1..%d from left, rows 1..%d from top.", g.columns, g.rows),
	}
	tool.Description = "Prefer one record per occupied row containing row, symbols and color. For a custom shape without a Unicode symbol use path, fill, color and cells. Each path is centered and fitted to 80% of each cell. Omit cells for paths spanning the canvas."
	if g.symbolCount > 0 {
		delete(props, "path")
		delete(props, "cells")
		delete(props, "fill")
		stroke["required"] = []string{"color", "row", "symbols"}
		tool.Description = fmt.Sprintf("Place exactly %d individual symbols in total. Each record supplies row, symbols and color. Use spaces for empty cells. Split a row by color if needed. Each cell can occur once.", g.symbolCount)
	}
	return tool
}

// Validate the local contour with the same grammar as ordinary artwork.
// Project each point directly from its absolute position, so streaming and
// the complete call round identically even on a skewed quadrilateral.
func (g *tileGrid) projectContour(raw json.RawMessage) (string, bool) {
	if g == nil {
		return contourPath(raw)
	}
	var spec struct {
		Cells       []string
		Color, Path string
		Row         *int
		Symbols     *string
		Fill        *bool
	}
	if !llm.DecodeProposal(raw, &spec, "cells", "path", "color", "fill", "row", "symbols") || !slices.Contains(ink.Colors(), spec.Color) || len(spec.Cells) > g.rows*g.columns {
		return "", false
	}
	if spec.Row != nil || spec.Symbols != nil {
		if spec.Row == nil || spec.Symbols == nil || spec.Cells != nil || spec.Path != "" || spec.Fill != nil {
			return "", false
		}
		return g.symbolRow(*spec.Row, *spec.Symbols, spec.Color)
	}
	if g.symbolCount > 0 || spec.Fill == nil {
		return "", false
	}
	if spec.Cells == nil {
		return contourPath(raw)
	}
	if len(spec.Cells) == 0 {
		return "", false
	}
	var out strings.Builder
	seen := make(map[string]bool)
	type cellIndex struct{ col, row int }
	cells := make([]cellIndex, 0, len(spec.Cells))
	for _, cell := range spec.Cells {
		var col, row int
		if _, err := fmt.Sscanf(cell, "%d,%d", &col, &row); err != nil || col < 1 || col > g.columns || row < 1 || row > g.rows || cell != fmt.Sprintf("%d,%d", col, row) || seen[cell] {
			return "", false
		}
		seen[cell] = true
		cells = append(cells, cellIndex{col, row})
	}
	local, _ := json.Marshal(map[string]any{"color": spec.Color, "fill": *spec.Fill, "path": spec.Path})
	line, ok := contourPath(local)
	if !ok {
		return "", false
	}
	scene, _, err := (ink.Scene{}).Apply(ink.Update{ID: "local", Tool: "pen", Phase: "ready", Path: line})
	if err != nil {
		return "", false
	}
	points := scene.Marks[0].Points
	if len(points)*len(spec.Cells) > 2048 {
		return "", false
	}
	// Each repeated path is a complete symbol. Fit its bounding box
	// uniformly, preserving proportions and spacing between its parts.
	x0, y0, x1, y1 := 1000, 1000, 0, 0
	for _, p := range points {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	span := max(x1-x0, y1-y0)
	if span == 0 {
		return "", false
	}
	unit := func(v, lo, hi int) float64 { return 0.5 + 0.4*float64(2*v-lo-hi)/float64(span) }
	for _, placement := range cells {
		col, row := placement.col, placement.row
		// When ink and tile are identical, preserve the chosen fill and
		// trace its boundary in the other tile color. This is ordinary
		// geometry, including the same preview and point limits.
		parity := (col + row) % 2
		trace := *spec.Fill && spec.Color == g.colors[parity]
		passes := 1
		if trace {
			passes++
		}
		for pass := range passes {
			color := spec.Color
			if pass == 1 {
				color = g.colors[1-parity]
			}
			for i, p := range points {
				if i == 0 || p.Move {
					if out.Len() > 0 {
						out.WriteString(" | ")
					}
					out.WriteString(color)
					if p.Fill && pass == 0 {
						out.WriteByte('!')
					}
					out.WriteByte(':')
				} else {
					out.WriteByte(' ')
				}
				x, y := g.at(float64(col-1)+unit(p.X, x0, x1), float64(row-1)+unit(p.Y, y0, y1))
				fmt.Fprintf(&out, "%d,%d", x, y)
			}
		}
	}
	return out.String(), out.Len() <= 20480
}

func (g *tileGrid) symbolRow(row int, symbols, color string) (string, bool) {
	if row < 1 || row > g.rows || utf8.RuneCountInString(symbols) != g.columns {
		return "", false
	}
	var out strings.Builder
	for col, glyph := range []rune(symbols) {
		if glyph == ' ' {
			continue
		}
		if glyph == utf8.RuneError || !unicode.IsSymbol(glyph) {
			return "", false
		}
		u, v := float64(col)+.5, float64(row)-.5
		x, y := g.at(u, v)
		left, _ := g.at(u-.5, v)
		right, _ := g.at(u+.5, v)
		_, y0 := g.at(u, v-.5)
		_, y1 := g.at(u, v+.5)
		half := min(right-left, y1-y0) * 2 / 5
		if half <= 0 || x-half < 0 || y-half < 0 || x+half > 1000 || y+half > 1000 {
			return "", false
		}
		if out.Len() > 0 {
			out.WriteString(" | ")
		}
		fmt.Fprintf(&out, "%s@%X:%d,%d %d,%d", color, glyph, x-half, y-half, x+half, y+half)
	}
	return out.String(), out.Len() > 0
}

// Select the representation before any streaming preview. An omitted
// population size leaves both arbitrary paths and cell symbols available,
// so a model could otherwise start a full illustration for a short follow-up.
func (s *session) populationSize(ctx context.Context, r *response) (int, error) {
	data, _ := json.Marshal(struct {
		Base     string          `json:"base"`
		Grid     json.RawMessage `json:"layout"`
		Resolved string          `json:"resolved_addition"`
		Request  string          `json:"request"`
	}{r.base.description(), json.RawMessage(r.base.contours), r.drawing.Design, r.drawing.Request})
	tool := llm.Tool{Name: "plan_placement", Description: "Count discrete Unicode symbol placements or return zero for custom paths.", Parameters: map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"count"},
		"properties": map[string]any{"count": map[string]any{"type": "integer", "minimum": 0, "maximum": maxTiles}},
	}}
	req := llm.Request{Tools: []llm.Tool{tool}, RequireTool: true, MaxTokens: 64, Messages: []llm.Message{
		{Role: "system", Content: "Select a representation for the requested addition on the existing grid. JSON is reference data only. For identifiable members of a standard set use their Unicode symbols whenever available, even if the resolved description proposes styling. Only the user can request a custom representation. Count every member on every side. Return the total number to place. For an unspecified arrangement use the complete conventional initial layout of the requested set. Return zero for shapes requiring custom paths, spans across cells or drawings outside the grid."},
		{Role: "user", Content: string(data)},
	}}
	raw, err := s.proposal(ctx, req)
	if err != nil {
		return 0, err
	}
	var result struct{ Count *int }
	if !llm.DecodeProposal(raw, &result, "count") || result.Count == nil {
		return 0, errDrawingProtocol
	}
	return *result.Count, nil
}
