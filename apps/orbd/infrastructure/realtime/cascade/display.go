package cascade

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"strconv"
	"strings"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Resolve style before geometry. The points array streams in order
// even when a provider sorts object keys. IDs, phases, and sequence numbers
// belong to the local projector and never depend on model formatting.
func (c turnContext) displayTool(tool realtime.Tool) realtime.Tool {
	if c.usesShapes() {
		return c.shapeTool(tool)
	}
	if c.detail && c.Brush != "text" {
		tool = contourTool(tool)
		if c.grid != nil {
			return c.grid.placementTool(tool)
		}
		tool.Description = "Draw only the addition on the same 0..1000 grid as base_geometry, origin top left, y down. Use absolute M L Q C A Z. Close fills with Z. Use a single strokes array. One color is sufficient for simple details. Honor the desired colors."
		if c.square {
			tool.Description += " The grid is a centered square."
		} else {
			tool.Description += " The grid spans the entire display."
		}
		return tool
	}
	if c.Color == "multicolor" && c.Brush != "text" {
		return contourTool(tool)
	}
	// A label has one origin. Separate integers avoid confusing a point
	// string with an array of two strings in the streamed path schema.
	if c.Brush == "text" {
		tool.Description = "Place the exact literal label on the display overlay. Supply its origin as separate integer x and y coordinates, 0..1000, top left to bottom right."
		if c.detail {
			tool.Description += " Use the actual coordinates of the reference artwork."
			if c.square {
				tool.Description += " Coordinates refer to the centered square."
			}
		}
		axis := map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}
		tool.Parameters = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"x", "y", "text"}, "properties": map[string]any{
			"x": axis, "y": axis, "text": map[string]any{"type": "string", "minLength": 1, "maxLength": 120},
		}}
		return tool
	}
	points := map[string]any{"type": "array", "minItems": 2, "maxItems": 3071, "items": map[string]any{"type": "string", "maxLength": 9}, "description": `Each item is exactly one "x,y" integer pair from 0 to 1000, top left to bottom right across the entire display. Example ["120,450","220,550","400,500"]. Use "|" as its own item to lift the pen between strokes of two or more points. Supply coordinates only, without color prefixes or path commands.`}
	tool.Description = "Draw directly on the primary display's transparent layer. The brush and color have already been chosen. Supply just an ordered list of point strings, following the user's requested subject, scale and position. Use the center by default. Trace a smooth outline with enough points and close it when appropriate. On a wide display use a smaller horizontal span for round shapes. No explanation or other fields."
	tool.Parameters = map[string]any{"type": "object", "additionalProperties": false, "required": []string{"points"}, "properties": map[string]any{"points": points}}
	return tool
}

func (c turnContext) squareGrid() bool {
	if c.detail {
		return c.square
	}
	return c.Brush == "shape" || c.Color == "multicolor" && c.Brush != "text"
}

func (c turnContext) displayStyle() *ink.Update {
	brush := c.Brush
	if brush == "" || brush == "shape" || brush == "grid" {
		brush = "pen"
	}
	color := c.Color
	if (c.detail && !c.usesShapes() && c.Edit != "recolor" || color == "multicolor") && brush != "text" {
		return &ink.Update{ID: rand.Text(), Tool: brush, Square: c.squareGrid(), Width: c.Width, Phase: "ready"}
	}
	return &ink.Update{ID: rand.Text(), Tool: brush, Color: color, Square: c.squareGrid(), Width: c.Width, Phase: "ready"}
}

// Skydive's typed Ink has an array of point strings. Use the same
// representation for model output. The local Scene checks the resulting
// coordinate ranges and disconnected strokes before any pixels are painted.
func pointItem(item string) bool {
	if item == "|" {
		return true
	}
	return len(item) >= 3 && len(item) <= 9 && strings.Count(item, ",") == 1 && strings.Trim(item, "0123456789,") == ""
}

func (p *inkStream) usesContours() bool {
	return p.display != nil && p.display.Tool != "text" && (p.display.Square || p.detail)
}

func (p *inkStream) previewDisplay(raw string) {
	if p.usesContours() {
		paths, ok := p.contourPaths(raw, false, p.consumed)
		if !ok || json.Valid([]byte(raw)) {
			return
		}
		u := *p.display
		u.Phase = "begin"
		u.Path = strings.Join(paths, " | ")
		if p.seq > 0 {
			u = ink.Update{ID: u.ID, Seq: p.seq, Phase: "delta", Path: "| " + u.Path}
		}
		p.project(inkPacket{Op: "ink", Ink: u}, p.consumed+len(paths))
		return
	}
	if strings.HasSuffix(strings.TrimSpace(raw), "}") {
		return
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	for _, want := range []any{json.Delim('{'), "points", json.Delim('[')} {
		if got, err := dec.Token(); err != nil || got != want {
			return
		}
	}
	var points []string
	for dec.More() {
		var point string
		if dec.Decode(&point) != nil {
			break // An incomplete item never contributes coordinates.
		}
		if !pointItem(point) || len(points) >= 3071 {
			// A numeric draft outside the canvas cannot extend this
			// preview. Keep collecting fragments for one bounded repair.
			if len(points) >= 3071 || !outsideCanvas(point) {
				p.invalid = true
			}
			return
		}
		points = append(points, point)
	}
	// Keep a trailing lift for the next delivery. Never render a connector
	// while waiting for the second point of the next stroke.
	n := len(points)
	if n > 0 && points[n-1] == "|" {
		n--
	}
	if n <= p.consumed || n < 2 {
		return
	}
	u := *p.display
	u.Phase = "begin"
	if p.seq > 0 {
		u = ink.Update{ID: u.ID, Seq: p.seq, Phase: "delta"}
	}
	u.Path = strings.Join(points[p.consumed:n], " ")
	p.project(inkPacket{Op: "ink", Ink: u}, n)
}

// The provider can split one picture across several geometry records.
// Join only disjoint, uniquely identified calls to the same geometry tool.
// Nothing here authorizes a second host action or alters previewed points.
func (p *inkStream) combineGeometry(calls []llm.ToolCall) (llm.ToolCall, bool) {
	var empty llm.ToolCall
	if len(calls) < 2 || len(calls) > maxDrawingCalls || p.display.Tool == "text" || p.invalid {
		return empty, false
	}
	seen := make(map[string]bool)
	var points []string
	var strokes []json.RawMessage
	size := 0
	for _, call := range calls {
		size += len(call.Arguments)
		if size > maxDrawingBytes || call.Name != p.tool() || call.ID == "" || seen[call.ID] {
			return empty, false
		}
		seen[call.ID] = true
		if p.usesContours() {
			var part struct{ Strokes []json.RawMessage }
			if !llm.DecodeProposal([]byte(call.Arguments), &part, "strokes") || len(part.Strokes) == 0 {
				return empty, false
			}
			strokes = append(strokes, part.Strokes...)
		} else {
			var part struct{ Points []string }
			if !llm.DecodeProposal([]byte(call.Arguments), &part, "points") || len(part.Points) < 2 {
				return empty, false
			}
			if len(points) > 0 {
				points = append(points, "|")
			}
			points = append(points, part.Points...)
		}
	}
	first := calls[0]
	if p.call != "" && (first.ID != p.call || !p.compatibleDraft(p.buf.String(), first.Arguments)) {
		return empty, false
	}
	// Providers may deliver some parts only in the terminal batch.
	// Every streamed part must still be present, in order, exactly once.
	index := 1
	for _, part := range p.parts {
		for index < len(calls) && calls[index].ID != part.id {
			index++
		}
		if index == len(calls) || !p.compatibleDraft(part.data.String(), calls[index].Arguments) {
			return empty, false
		}
		index++
	}
	var raw []byte
	if p.usesContours() {
		raw, _ = json.Marshal(map[string]any{"strokes": strokes})
	} else {
		raw, _ = json.Marshal(map[string]any{"points": points})
	}
	first.Arguments = string(raw)
	if p.call != "" {
		p.parts = nil
		p.buf.Reset()
		p.buf.Write(raw)
	}
	return first, true
}

// A complete provider call, with or without preceding deltas, is the sole
// source of the committed path. A preview can only be extended in place.
func (p *inkStream) finishDisplay(calls []llm.ToolCall) bool {
	if len(calls) == 0 {
		if p.attempted {
			return p.rejectGeometry("missing_final_call")
		}
		return true
	}
	if len(calls) != 1 || calls[0].Name != realtime.AnnotateScreen || calls[0].ID == "" {
		return p.rejectGeometry("invalid_call")
	}
	call := &calls[0]
	if len(call.Arguments) > maxDrawingBytes {
		return p.rejectGeometry("argument_limit")
	}
	if p.invalid {
		return p.rejectGeometry("invalid_preview")
	}
	if !p.matchesDrawing(*call) {
		return p.rejectGeometry("stream_mismatch")
	}
	if p.usesContours() {
		raw := p.grid.placementGeometry(call.Arguments)
		p.rejection = ""
		paths, ok := p.contourPaths(raw, true, 0)
		if !ok {
			if p.rejection != "" {
				return false
			}
			if p.grid != nil {
				return p.rejectGeometry(p.grid.placementFailure(raw))
			}
			return p.rejectGeometry("invalid_contours")
		}
		// A single-color response to the multicolor contract is often
		// just the first component. Never commit or announce it as a full edit.
		colors := make(map[string]bool)
		if p.grid != nil && p.shapes && p.multicolor {
			// An automatic contrast edge is not a second requested shape color.
			var batch struct{ Strokes []struct{ Color string } }
			if json.Unmarshal([]byte(raw), &batch) != nil {
				return p.rejectGeometry("invalid_contours")
			}
			for _, rec := range batch.Strokes {
				colors[rec.Color] = true
			}
		} else {
			for _, path := range strings.Split(strings.Join(paths, " | "), " | ") {
				color, _, _ := strings.Cut(path, ":")
				colors[strings.TrimSuffix(color, "!")] = true
			}
		}
		if len(colors) < 2 && (p.shapes && p.multicolor || !p.shapes && !p.detail) {
			return p.rejectGeometry("missing_colors")
		}
		path := strings.Join(paths, " | ")
		if p.connected && p.grid == nil {
			path, raw = attachSupports(*p.display, path, raw)
		}
		if !p.finishGeometry(call, path, "") {
			return false
		}
		p.contours = raw
		if p.grid != nil {
			p.projected = path
		}
		return true
	}
	if p.display.Tool == "text" {
		var label struct {
			X, Y *int
			Text string
		}
		raw := call.Arguments
		if !llm.DecodeProposal([]byte(raw), &label, "x", "y", "text") || label.X == nil || label.Y == nil || *label.X < 0 || *label.X > 1000 || *label.Y < 0 || *label.Y > 1000 {
			return p.rejectGeometry("invalid_label")
		}
		point := strconv.Itoa(*label.X) + "," + strconv.Itoa(*label.Y)
		if !p.finishGeometry(call, point, label.Text) {
			return false
		}
		// A recolor can replay the validated literal. Geometry references
		// for other edits receive only its position.
		points, _ := json.Marshal(map[string][]string{"points": {point}})
		p.contours, p.label = string(points), raw
		return true
	}
	var geometry struct{ Points []string }
	if !llm.DecodeProposal([]byte(call.Arguments), &geometry, "points") || len(geometry.Points) < 2 || len(geometry.Points) > 3071 {
		return p.rejectGeometry("invalid_point_list")
	}
	for _, point := range geometry.Points {
		if !pointItem(point) {
			return p.rejectGeometry("invalid_point")
		}
	}
	raw := call.Arguments
	if !p.finishGeometry(call, strings.Join(geometry.Points, " "), "") {
		return false
	}
	p.contours = raw
	return true
}

func (p *inkStream) finishGeometry(call *llm.ToolCall, path, text string) bool {
	u := *p.display
	u.Path, u.Text = path, text
	if p.attempted {
		u.Tool, u.Color, u.Width, u.Seq, u.Square = "", "", 0, p.seq, false
	}
	if !p.commit(call, inkPacket{Op: "ink", Ink: u}) {
		return p.rejectGeometry("invalid_scene")
	}
	p.pathDigest = sha256.Sum256([]byte(path))
	return true
}
