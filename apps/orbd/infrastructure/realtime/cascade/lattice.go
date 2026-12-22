package cascade

import (
	"encoding/json"
	"slices"

	"orb.local/core/llm"
)

type lineFamily struct {
	from, to  int
	positions []int
}

func (f *lineFamily) add(position, start, end int) bool {
	lo, hi := min(start, end), max(start, end)
	if len(f.positions) >= maxGridLines || len(f.positions) > 0 && (f.from != lo || f.to != hi) {
		return false
	}
	f.from, f.to = lo, hi
	f.positions = append(f.positions, position)
	return true
}

// The observed lines are cell centers. The perpendicular endpoints must
// coincide with the first and last lines, with no implied missing edges.
func (f *lineFamily) bounds(across *lineFamily) (float64, float64, bool) {
	slices.Sort(f.positions)
	n := len(f.positions) - 1
	lo, hi := across.from, across.to
	if n < 1 || lo != f.positions[0] || hi != f.positions[n] {
		return 0, 0, false
	}
	// At an exact half-unit tie, retain the observed rounding direction
	// through bilinear interpolation. The caller verifies each rounded
	// position exactly, including any inconsistent tie decisions.
	var bias float64
	for i, p := range f.positions {
		if i > 0 && p == f.positions[i-1] {
			return 0, 0, false
		}
		switch 2 * ((p-lo)*n - i*(hi-lo)) {
		case n:
			bias = 1e-7
		case -n:
			bias = -1e-7
		}
	}
	half := float64(hi-lo) / (2 * float64(n))
	return float64(lo) - half + bias, float64(hi) + half + bias, true
}

// Skydive's typed lines have two explicit endpoints. Orb can recover a
// placement frame from their confirmed coordinates alone. Never invent a
// crossing from nearby points, a freehand stroke, or an enclosing rectangle.
func lineFrame(records []json.RawMessage) *tileGrid {
	if len(records) < 5 || len(records) > maxContours {
		return nil
	}
	var rows, columns lineFamily
	colors := make(map[string]bool)
	first := len(records)
	shapes := make([]shapeSpec, len(records))
	for i, raw := range records {
		s := &shapes[i]
		if !llm.DecodeProposal(raw, s, "kind", "points", "color", "fill") || s.Kind == nil {
			return nil
		}
		if _, ok := s.outline(); !ok {
			return nil
		}
		if *s.Kind != "line" {
			continue
		}
		first = min(first, i)
		colors[s.Color] = true
		p := s.Points
		switch {
		case p[1] == p[3]:
			if !rows.add(p[1], p[0], p[2]) {
				return nil
			}
		case p[0] == p[2]:
			if !columns.add(p[0], p[1], p[3]) {
				return nil
			}
		default:
			return nil
		}
	}
	// Four outer lines alone are indistinguishable from a rectangle.
	if len(rows.positions)+len(columns.positions) < 5 {
		return nil
	}
	left, right, ok := columns.bounds(&rows)
	if !ok {
		return nil
	}
	top, bottom, ok := rows.bounds(&columns)
	if !ok {
		return nil
	}
	g := &tileGrid{rows: len(rows.positions), columns: len(columns.positions), lines: true,
		corners: [4]contourPoint{{left, top}, {right, top}, {right, bottom}, {left, bottom}}}
	for i, x := range columns.positions {
		if actual, _ := g.at(float64(i)+0.5, 0.5); actual != x {
			return nil
		}
	}
	for i, y := range rows.positions {
		if _, actual := g.at(0.5, float64(i)+0.5); actual != y {
			return nil
		}
	}
	// Only a known uniform palette can provide a contrast outline. A
	// covering fill painted after a line obscures part of the frame.
	background := ""
	for i, s := range shapes {
		p := s.Points
		if *s.Kind == "rect" && *s.Fill && p[0] <= rows.from && p[1] <= columns.from && p[2] >= rows.to && p[3] >= columns.to {
			if i >= first {
				return nil
			}
			background = s.Color
		}
	}
	if colors[background] {
		return nil
	}
	if len(colors) == 1 {
		g.colors = [2]string{background, shapes[first].Color}
	}
	return g
}
