package cascade

import (
	"encoding/json"
	"slices"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Skydive separates identified geometry from ink samples. Orb uses its
// existing square projection and assigns IDs locally after confirmation.
// Both geometry forms lower to the same bounded absolute path (ADR 055).
type shapeSpec struct {
	Kind        *string
	Points      primitivePoints
	SpanPercent *int `json:"span_percent,omitempty"`
	Path        *string
	Color       string
	Fill        *bool
}

func (s shapeSpec) outline() (string, bool) {
	if s.Fill == nil || !slices.Contains(ink.Colors(), s.Color) {
		return "", false
	}
	// A circle or square at a known address has one free dimension.
	// Lower its fraction of a pitch into the same retained local path.
	if s.SpanPercent != nil {
		if s.Kind == nil || s.Path != nil || s.Points != nil || *s.SpanPercent < 1 || *s.SpanPercent > 100 {
			return "", false
		}
		half := 1000 * *s.SpanPercent / 200
		switch *s.Kind {
		case "circle":
			s.Points = primitivePoints{500, 500, half}
		case "square":
			s.Points = primitivePoints{500 - half, 500 - half, 2 * half}
		default:
			return "", false
		}
	}
	if s.Kind == nil && s.Points == nil {
		if s.Path == nil || len(*s.Path) > 2048 {
			return "", false
		}
		return *s.Path, true
	}
	if s.Kind == nil || s.Points == nil || s.Path != nil {
		return "", false
	}
	return primitivePath(*s.Kind, s.Points, *s.Fill)
}

const primitiveSyntax = "Use kind and a flat integer points array for exact geometry. Circle [cx,cy,r], square [left,top,sideLength], " + otherPrimitives

const otherPrimitives = "rect [left,top,right,bottom], line [x1,y1,x2,y2], arc [cx,cy,r,start,end] in clockwise degrees 0..360 from the right, polyline or polygon [x1,y1,x2,y2,...]. Use polygon for a closed figure with at least three vertices in perimeter order. It closes automatically. No self-intersections. Circles, squares, rectangles and polygons allow fill=true. A filled polyline must repeat the first vertex at the end. Use fill=false for outlines."

const addressedPrimitives = "For circle and square give span_percent ONLY for size. It measures diameter or side as a percentage of ONE grid spacing. No points, radius or center. Honor explicit sizes and relative proportions. For a standard occupant without a requested size use the symbol width of 80 percent. For other shapes omit span_percent and give local points as a flat integer array: " + otherPrimitives

func primitiveFields(props map[string]any) {
	props["kind"] = map[string]any{"type": "string", "enum": primitiveKinds(), "description": "Use with points. Omit path."}
	props["points"] = map[string]any{"type": "array", "minItems": 3, "maxItems": maxPrimitiveValues, "items": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}, "description": primitiveSyntax}
}

func (c turnContext) shapeTool(tool realtime.Tool) realtime.Tool {
	tool = contourTool(tool)
	stroke := tool.Parameters["properties"].(map[string]any)["strokes"].(map[string]any)["items"].(map[string]any)
	props := stroke["properties"].(map[string]any)
	for _, key := range []string{"bands", "horizontal", "tiles", "path"} {
		delete(props, key)
	}
	stroke["required"] = []string{"kind", "points", "color", "fill"}
	if color := c.Color; color != "" && color != "multicolor" {
		props["color"] = map[string]any{"type": "string", "enum": []string{color}}
	}
	tool.Description = "Draw exact geometric shapes in one strokes array, back to front. Use coordinates 0..1000 with the origin at the top left and y increasing downward. Keep each entire shape inside the drawing."
	if c.Color == "multicolor" && !c.detail {
		tiles := tileSchema()
		tiles["description"] = "For a grid use a single filled rect with tiles. Its color is the background or first cell. Use a different alternate color for the lines or alternating cells."
		props["tiles"] = tiles
		tool.Description += " For a regular grid supply one filled rect with tiles, never individual lines or cells."
	}
	if c.grid != nil {
		stroke["required"] = []string{"kind", "color", "fill", "cells"}
		props["kind"].(map[string]any)["description"] = "Centered at each address."
		props["points"].(map[string]any)["description"] = addressedPrimitives
		props["span_percent"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "Required for circles (diameter) and squares (side) as percent of one spacing. Omit points for these shapes."}
		props["cells"] = c.grid.cellSchema()
		tool.Description = "Draw exact geometric shapes back to front. Each shape requires cells. " + cellAddresses + " Local points have a top-left origin with y increasing downward. " + cellGeometry
	} else if c.squareGrid() {
		tool.Description += " The design area is a centered square."
	} else {
		tool.Description += " Coordinates match the full display of the referenced drawing."
	}
	return tool
}

func (c turnContext) usesShapes() bool {
	return c.Brush == "shape" && c.Layout == nil && (c.grid == nil || c.grid.symbolCount == 0) && c.Edit != "edit_object" && c.Edit != "recolor"
}

// Check the selected style before preview as well as at terminal delivery.
// A local edit can change a member's color without changing sibling styles.
func (p *inkStream) projectRecord(raw json.RawMessage) (string, bool) {
	if p.shapes {
		var s struct {
			shapeSpec
			Tiles json.RawMessage
			Cells []string
		}
		if !llm.DecodeProposal(raw, &s, "kind", "points", "span_percent", "color", "fill", "cells", "tiles") || s.Kind == nil ||
			p.display.Color != "" && p.display.Color != s.Color || p.grid != nil && len(s.Cells) == 0 ||
			s.Tiles != nil && (!p.multicolor || p.detail || *s.Kind != "rect") {
			return "", false
		}
	}
	return p.grid.projectContour(raw)
}
