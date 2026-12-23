package cascade

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// A single illustration can include dozens of small ornaments. Limit
// records separately from the scene's 2048 points and 20 KiB path budget.
const maxContours = 64

// Like Skydive's separate geometric commands, an illustration has multiple
// independent parts. Only the local numeric ink format reaches the host.
func contourTool(tool realtime.Tool) realtime.Tool {
	tool.Description = `Draw a recognizable multicolor illustration on transparent glass. Use a centered square 1000 by 1000 design grid, top left origin with y increasing down. Design a large bold icon with a distinct silhouette and coherent proportions. Use several colors on the subject itself. Layer it back to front. Start with a solid filled base silhouette underneath stripes or patterns so no unintended hole can show through. Use a shared attachment point for connected parts. Every spoke or petal should begin and end inside the central hub. Extend supports behind the body. Overlap adjacent parts by at least 20 grid units. Align paired details and attach every line to its intended endpoints. Draw smooth closed filled shapes in several contrasting colors for the main parts, then add smaller expressive details. Use open lines for fine outlines. For a custom contour use path without kind or points. Start with M x y. Use absolute L x y, Q cx cy x y or C c1x c1y c2x c2y x y. End a filled path with Z. Use absolute M L Q C A Z with coordinates 0..1000. For simple geometry use kind and points instead of path. No relative commands, XML or descriptive text. Include ALL parts in one strokes array, with at least two distinct colors. For a regular grid use one filled convex quadrilateral with tiles (rows, columns, alternate). For alternating cells its color starts at the top left. For intersecting lines set tiles.lines=true, use the background color and alternate for line color, counting lines including both boundaries. Never draw individual cells or grid lines. For other designs aim for 6 to 16 purposeful shapes.`
	stroke := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"color", "fill"}, "properties": map[string]any{
		"color":      map[string]any{"type": "string", "enum": ink.Colors()},
		"tiles":      tileSchema(),
		"bands":      map[string]any{"type": "array", "minItems": 2, "maxItems": 8, "items": map[string]any{"type": "string", "enum": ink.Colors()}, "description": "Only for stripes. Ordered colors clipped across the FULL closed silhouette, vertical by default. Omit on plain shapes."},
		"horizontal": map[string]any{"type": "boolean", "description": "Only for horizontal bands."},
		"fill":       map[string]any{"type": "boolean"},
		"path":       map[string]any{"type": "string", "maxLength": 2048, "description": "A single contour. Example: M 300 530 Q 500 720 700 530 Q 500 620 300 530 Z"},
	}}
	primitiveFields(stroke["properties"].(map[string]any))
	tool.Parameters = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"strokes"}, "properties": map[string]any{"strokes": map[string]any{"type": "array", "maxItems": maxContours, "minItems": 1, "items": stroke}}}
	return tool
}

type contourPoint struct{ x, y float64 }

func (a contourPoint) mix(b contourPoint, t float64) contourPoint {
	return contourPoint{a.x + (b.x-a.x)*t, a.y + (b.y-a.y)*t}
}

type pathReader string

func (s *pathReader) number() (float64, bool) {
	path := strings.TrimLeft(string(*s), ", \r\n\t")
	n := 0
	for n < len(path) && (path[n] >= '0' && path[n] <= '9' || path[n] == '.') {
		n++
	}
	if n == 0 {
		return 0, false
	}
	v, err := strconv.ParseFloat(path[:n], 64)
	*s = pathReader(path[n:])
	return v, err == nil && v >= 0 && v <= 1000
}

// Convert ellipse endpoints to center coordinates using SVG 2 appendix
// B.2.4 and B.2.5, then sample at most 32 segments. Reject excursions
// outside the canvas rather than clipping or passing markup to AppKit.
// https://www.w3.org/TR/SVG/implnote.html#ArcConversionEndpointToCenter
func (s *pathReader) arc(start contourPoint, add func(contourPoint)) bool {
	var args [7]float64
	for i := range args {
		n, ok := s.number()
		if !ok {
			return false
		}
		args[i] = n
	}
	rx, ry, rotation, large, sweep := args[0], args[1], args[2], args[3], args[4]
	end := contourPoint{args[5], args[6]}
	if rx < 0.01 || ry < 0.01 || rotation > 360 || (large != 0 && large != 1) || (sweep != 0 && sweep != 1) || end == start {
		return false
	}
	sin, cos := math.Sincos(rotation * math.Pi / 180)
	dx, dy := (start.x-end.x)/2, (start.y-end.y)/2
	x, y := (cos*dx+sin*dy)/rx, (cos*dy-sin*dx)/ry
	scale := math.Hypot(x, y)
	if scale < 1e-10 {
		return false
	}
	if scale > 1 {
		rx *= scale
		ry *= scale
		x /= scale
		y /= scale
		scale = 1
	}
	k := math.Sqrt(1-scale*scale) / scale
	if large == sweep {
		k = -k
	}
	cx, cy := k*y, -k*x
	a := math.Atan2(y-cy, x-cx)
	delta := math.Atan2(-y-cy, -x-cx) - a
	if sweep == 1 && delta < 0 {
		delta += 2 * math.Pi
	}
	if sweep == 0 && delta > 0 {
		delta -= 2 * math.Pi
	}
	count := int(math.Ceil(math.Abs(delta) * 16 / math.Pi))
	for i := 1; i < count; i++ {
		v, u := math.Sincos(a + delta*float64(i)/float64(count))
		px, py := rx*(cx+u), ry*(cy+v)
		q := contourPoint{(start.x+end.x)/2 + cos*px - sin*py, (start.y+end.y)/2 + sin*px + cos*py}
		if q.x < -1e-7 || q.x > 1000.0000001 || q.y < -1e-7 || q.y > 1000.0000001 {
			return false
		}
		add(q)
	}
	add(end)
	return true
}

// A bounded absolute path grammar. Fixed subdivisions keep an extension's
// prefix stable. No SVG document, markup, URLs or external renderer.
func contourPath(raw json.RawMessage) (string, bool) {
	path, _ := parseContour(raw)
	return path, path != ""
}

func parseContour(raw json.RawMessage) (string, *tileGrid) {
	var c struct {
		shapeSpec
		Bands      []string
		Tiles      json.RawMessage
		Horizontal bool
	}
	if !llm.DecodeProposal(raw, &c, "color", "fill", "path", "kind", "points", "bands", "horizontal", "tiles") {
		return "", nil
	}
	path, ok := c.outline()
	if !ok {
		return "", nil
	}
	if c.Tiles != nil {
		if !*c.Fill || c.Bands != nil || c.Horizontal {
			return "", nil
		}
		return tileContour(path, c.Color, c.Tiles)
	}
	// Independent moves in a single brush record are common for paired
	// details. Convert each move into an explicit lift, even across chunks.
	rawPath := strings.TrimSpace(path)
	if !strings.HasPrefix(rawPath, "M") {
		return "", nil
	}
	parts := strings.Split(rawPath[1:], "M")
	if len(parts) > maxContours || c.Horizontal && c.Bands == nil || c.Bands != nil && (len(parts) != 1 || !*c.Fill) {
		return "", nil
	}
	for i, part := range parts {
		line, ok := flattenContour(pathReader(strings.TrimSpace("M"+part)), c.Color, *c.Fill)
		if !ok {
			return "", nil
		}
		parts[i] = line
	}
	if c.Bands != nil {
		path, _ := stripeContour(parts[0], c.Bands, c.Horizontal)
		return path, nil
	}
	return strings.Join(parts, " | "), nil
}

func flattenContour(path pathReader, color string, fill bool) (string, bool) {
	var start, at contourPoint
	var vertices []string
	add := func(q contourPoint) {
		v := strconv.Itoa(int(math.Round(q.x))) + "," + strconv.Itoa(int(math.Round(q.y)))
		if len(vertices) == 0 || v != vertices[len(vertices)-1] {
			vertices = append(vertices, v)
		}
		at = q
	}
	var op byte
	for path != "" {
		if len(vertices) > 2048 {
			return "", false
		}
		if strings.ContainsRune("MLQCAZz", rune(path[0])) {
			op, path = path[0], path[1:]
		}
		if op == 'Z' || op == 'z' {
			if len(vertices) < 2 || strings.TrimSpace(string(path)) != "" {
				return "", false
			}
			add(start)
			break
		}
		count := 1
		switch op {
		case 'M':
			if len(vertices) != 0 {
				return "", false
			}
		case 'A':
			if len(vertices) == 0 || !path.arc(at, add) {
				return "", false
			}
			path = pathReader(strings.TrimSpace(string(path)))
			continue
		case 'L', 'Q', 'C':
			if len(vertices) == 0 {
				return "", false
			}
			if op == 'Q' {
				count = 2
			} else if op == 'C' {
				count = 3
			}
		default:
			return "", false
		}
		v := [4]contourPoint{at}
		for i := 1; i <= count; i++ {
			x, ok := path.number()
			if !ok {
				return "", false
			}
			y, ok := path.number()
			if !ok {
				return "", false
			}
			v[i] = contourPoint{x, y}
		}
		if op == 'M' {
			start = v[1]
			op = 'L'
		}
		if count == 1 {
			add(v[1])
		} else {
			// De Casteljau evaluation for quadratic and cubic curves.
			for step := 1; step <= 12; step++ {
				q := v
				for n := count; n > 0; n-- {
					for i := 0; i < n; i++ {
						q[i] = q[i].mix(q[i+1], float64(step)/12)
					}
				}
				add(q[0])
			}
		}
		path = pathReader(strings.TrimSpace(string(path)))
	}
	if len(vertices) < 2 {
		return "", false
	}
	if fill {
		add(start)
		if len(vertices) < 4 {
			return "", false
		}
		color += "!"
	}
	return color + ":" + strings.Join(vertices, " "), true
}

// Skip already projected records during streaming. The final call
// revalidates every record, including immutable colors and geometry.
func contours(raw string, final bool, skip int) ([]string, bool) {
	return (*tileGrid)(nil).contours(raw, final, skip)
}

func (g *tileGrid) contours(raw string, final bool, skip int) ([]string, bool) {
	return (&inkStream{grid: g}).contourPaths(raw, final, skip)
}

func (p *inkStream) contourPaths(raw string, final bool, skip int) ([]string, bool) {
	g := p.grid
	var data []json.RawMessage
	if final {
		var out struct{ Strokes []json.RawMessage }
		if !llm.DecodeProposal([]byte(raw), &out, "strokes") {
			return nil, false
		}
		data = out.Strokes
	} else {
		dec := json.NewDecoder(strings.NewReader(raw))
		for _, want := range []any{json.Delim('{'), "strokes", json.Delim('[')} {
			if got, err := dec.Token(); err != nil || got != want {
				return nil, false
			}
		}
		var lastEnd int64
		for dec.More() && len(data) <= maxContours {
			var item json.RawMessage
			if dec.Decode(&item) != nil {
				break
			}
			data = append(data, item)
			lastEnd = dec.InputOffset()
		}
		// A comma proves this is an interior record. Reserve the last
		// contour for strict final validation, even if its closing brace
		// arrives in a separate fragment from the envelope.
		if lastEnd > 0 && !strings.HasPrefix(strings.TrimSpace(raw[lastEnd:]), ",") {
			data = data[:len(data)-1]
		}
	}
	if len(data) <= skip || len(data) > maxContours {
		return nil, false
	}
	if g != nil {
		if !final && len(data) > 0 {
			// A mixed or incomplete draft cannot change the coordinate frame.
			if normalized := slices.Clone(data); g.rendererRows(normalized) {
				data = normalized
			} else if g.symbolCount > 0 {
				// Validate the whole prefix, including already projected
				// rows. A later record cannot change its coordinate frame.
				for _, item := range data {
					if !llm.DecodeProposal(item, &struct{}{}, "row", "symbols", "color") {
						return nil, false
					}
				}
			}
		}
		if reason := g.checkMembers(data); reason != "" {
			if final {
				p.rejectGeometry(reason)
			}
			return nil, false
		}
		total, unique := symbolOccupancy(data)
		if !unique || final && g.symbolCount > 0 && total != g.symbolCount {
			return nil, false
		}
	}
	data = data[skip:]
	paths := make([]string, len(data))
	for i, item := range data {
		path, ok := p.projectRecord(item)
		if !ok {
			return nil, false
		}
		paths[i] = path
	}
	return paths, true
}
