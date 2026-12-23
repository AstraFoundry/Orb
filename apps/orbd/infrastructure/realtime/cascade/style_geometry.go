package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

// Like Skydive's distinction between style and identified geometry (ADR
// 055), expose only authored paint. Contrast outlines belong to projection.
// A striped silhouette's placeholder color does not paint a visible band.
func (p *canvasPlan) styleColors() []string {
	_, palette := p.styleGeometry(nil)
	return palette
}

// Map all sources simultaneously. A swap must not read a color written
// earlier in the same edit. An empty or unchanged proposal grants no edit.
func (p *canvasPlan) restyle(changes map[string]string) (*canvasPlan, bool) {
	if len(changes) == 0 || len(changes) > len(ink.Colors()) {
		return nil, false
	}
	for _, color := range changes {
		if !slices.Contains(ink.Colors(), color) {
			return nil, false
		}
	}
	raw, palette := p.styleGeometry(changes)
	changed := false
	for from, to := range changes {
		if !slices.Contains(palette, from) {
			return nil, false
		}
		changed = changed || from != to
	}
	if !changed {
		return nil, false
	}
	replace := func(source string) string {
		if color, ok := changes[source]; ok {
			return color
		}
		return source
	}
	next := *p
	next.contours = raw
	next.Color = replace(palette[0])
	for _, color := range palette[1:] {
		if replace(color) != next.Color {
			next.Color = "multicolor"
			break
		}
	}
	if p.layout != nil {
		layout := *p.layout
		layout.First, layout.Alternate = replace(layout.First), replace(layout.Alternate)
		if !layout.valid() {
			return nil, false
		}
		next.layout = &layout
	}
	// A fill must not obscure a confirmed lattice of typed lines.
	if gridFromGeometry(p.contours) != nil && gridFromGeometry(raw) == nil {
		return nil, false
	}
	if p.objects != nil {
		catalog := *p.objects
		catalog.Objects = slices.Clone(catalog.Objects)
		for i := range catalog.Objects {
			item := &catalog.Objects[i]
			item.Color = replace(item.Color)
		}
		next.objects = &catalog
	}
	// The original projection stays immutable. finishDisplay and the
	// correlated dispatch derive these values from the new stroke.
	next.Palette, next.projected, next.pathDigest = nil, "", [32]byte{}
	return &next, true
}

// Walk the same retained fields for discovery and application. Keep paths,
// dimensions, placement records, label content and stroke order opaque.
func (p *canvasPlan) styleGeometry(changes map[string]string) (string, []string) {
	if p == nil || p.contours == "" || len(p.contours) > maxDrawingBytes {
		return "", nil
	}
	var source []string
	mapColor := func(name string) string {
		if !slices.Contains(source, name) {
			source = append(source, name)
		}
		if replacement, ok := changes[name]; ok {
			return replacement
		}
		return name
	}
	var batch contourBatch
	if !llm.DecodeProposal([]byte(p.contours), &batch, "strokes") {
		var line struct{ Points []string }
		if !llm.DecodeProposal([]byte(p.contours), &line, "points") || len(line.Points) == 0 || p.brush == "text" && p.label == "" {
			return "", nil
		}
		color := p.Color
		if color == "" && len(p.Palette) == 1 {
			color = p.Palette[0]
		}
		if !slices.Contains(ink.Colors(), color) {
			return "", nil
		}
		return p.contours, []string{color}
	}
	if len(batch.Strokes) == 0 || len(batch.Strokes) > maxContours {
		return "", nil
	}
	for i, raw := range batch.Strokes {
		var record map[string]json.RawMessage
		var color string
		if !llm.DecodeProposal(raw, &record, "color", "path", "fill", "kind", "points", "span_percent", "cells", "row", "symbols", "tiles", "bands", "horizontal") ||
			json.Unmarshal(record["color"], &color) != nil || !slices.Contains(ink.Colors(), color) {
			return "", nil
		}
		switch {
		case record["bands"] != nil:
			var bands []string
			if record["tiles"] != nil || json.Unmarshal(record["bands"], &bands) != nil || len(bands) < 2 || len(bands) > 8 {
				return "", nil
			}
			for j, band := range bands {
				if !slices.Contains(ink.Colors(), band) {
					return "", nil
				}
				bands[j] = mapColor(band)
			}
			if changes != nil {
				record["bands"], _ = json.Marshal(bands)
			}
		case record["tiles"] != nil:
			var tiles map[string]json.RawMessage
			var alternate string
			if !llm.DecodeProposal(record["tiles"], &tiles, "rows", "columns", "alternate", "lines", "dot_inset") ||
				json.Unmarshal(tiles["alternate"], &alternate) != nil || !slices.Contains(ink.Colors(), alternate) || color == alternate {
				return "", nil
			}
			color, alternate = mapColor(color), mapColor(alternate)
			if color == alternate {
				return "", nil
			}
			if changes != nil {
				tiles["alternate"], _ = json.Marshal(alternate)
				record["tiles"], _ = json.Marshal(tiles)
			}
		default:
			color = mapColor(color)
		}
		if changes != nil {
			record["color"], _ = json.Marshal(color)
			batch.Strokes[i], _ = json.Marshal(record)
		}
	}
	if changes == nil {
		return p.contours, source
	}
	raw, err := json.Marshal(batch)
	if err != nil || len(raw) > maxDrawingBytes {
		return "", nil
	}
	return string(raw), source
}

// A deduplicated palette loses band order, repeated colors and the
// distinction between outlines and fills. Retain these roles in the
// planning view without giving the model coordinates or label text.
type paintGroup struct {
	Role    string   `json:"role"`
	Colors  []string `json:"colors"`
	Counts  []int    `json:"cell_counts,omitempty"`
	TopLeft string   `json:"top_left,omitempty"`
	Members int      `json:"members,omitempty"`
	Symbols string   `json:"symbols,omitempty"`
	Kind    string   `json:"kind,omitempty"`
}

func (p *canvasPlan) paintOrder() []paintGroup {
	var batch struct {
		Strokes []struct {
			Color            string
			Fill, Horizontal bool
			Symbols, Kind    string
			Cells            []string
			Bands            []string
			Tiles            *struct {
				Rows, Columns int
				Alternate     string
				Lines         bool
			}
		}
	}
	if json.Unmarshal([]byte(p.contours), &batch) != nil || len(batch.Strokes) > maxContours {
		return nil
	}
	var result []paintGroup
	for _, stroke := range batch.Strokes {
		part := paintGroup{Role: "stroke", Colors: []string{stroke.Color}, Kind: stroke.Kind}
		switch {
		case len(stroke.Bands) > 0:
			part = paintGroup{Role: "bands_left_to_right", Colors: stroke.Bands}
			if stroke.Horizontal {
				part.Role = "bands_top_to_bottom"
			}
		case stroke.Tiles != nil:
			part = paintGroup{Role: "alternating_cells", Colors: []string{stroke.Color, stroke.Tiles.Alternate}}
			if stroke.Tiles.Lines {
				part.Role = "background_and_lines"
			} else if stroke.Fill && stroke.Tiles.Rows > 0 && stroke.Tiles.Columns > 0 {
				// The tile projector starts at (0,0) and alternates by row+column parity.
				cells := stroke.Tiles.Rows * stroke.Tiles.Columns
				part.TopLeft = stroke.Color
				part.Counts = []int{cells - cells/2, cells / 2}
			}
		case stroke.Symbols != "":
			part.Role = "symbol_row"
			part.Symbols = strings.ReplaceAll(stroke.Symbols, " ", "")
			part.Members = utf8.RuneCountInString(part.Symbols)
		case len(stroke.Cells) > 0:
			part.Role, part.Members = "placed_shapes", len(stroke.Cells)
		case stroke.Fill:
			part.Role = "fill"
		}
		result = append(result, part)
	}
	return result
}
