package cascade

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"strings"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Resolve style before geometry. The points array streams in order
// even when a provider sorts object keys. IDs, phases, and sequence numbers
// belong to the local projector and never depend on model formatting.
func (c turnContext) displayTool(tool realtime.Tool) realtime.Tool {
	if c.Color == "multicolor" && c.Brush != "text" {
		return contourTool(tool)
	}
	points := map[string]any{"type": "array", "minItems": 2, "maxItems": 3071, "items": map[string]any{"type": "string", "maxLength": 9}, "description": `Each item is exactly one "x,y" integer pair from 0 to 1000, top left to bottom right across the entire display. Example ["120,450","220,550","400,500"]. Use "|" as its own item to lift the pen between strokes of two or more points. Supply coordinates only, without color prefixes or path commands.`}
	props := map[string]any{"points": points}
	required := []string{"points"}
	tool.Description = "Draw directly on the primary display's transparent layer. The brush and color have already been chosen. Supply just an ordered list of point strings, following the user's requested subject, scale and position. Use the center by default. Trace a smooth outline with enough points and close it when appropriate. On a wide display use a smaller horizontal span for round shapes. No explanation or other fields."
	if c.Brush == "text" {
		tool.Description = "Place the requested literal label on the primary display overlay. Supply one x,y point and the exact text."
		points["minItems"], points["maxItems"] = 1, 1
		props["text"] = map[string]any{"type": "string", "maxLength": 120}
		required = append(required, "text")
	}
	tool.Parameters = map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
	return tool
}

func (c turnContext) displayStyle() *ink.Update {
	brush := c.Brush
	if brush == "" {
		brush = "pen"
	}
	color := c.Color
	if color == "multicolor" && brush != "text" {
		return &ink.Update{ID: rand.Text(), Tool: brush, Square: true, Width: c.Width, Phase: "ready"}
	}
	return &ink.Update{ID: rand.Text(), Tool: brush, Color: color, Width: c.Width, Phase: "ready"}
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

func (p *inkStream) previewDisplay(raw string) {
	if p.display.Square {
		paths, ok := contours(raw, false, p.consumed)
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
			p.invalid = true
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
	if len(calls) > 32 || p.display.Tool == "text" || p.invalid {
		return empty, false
	}
	seen := make(map[string]bool)
	var points []string
	var strokes []json.RawMessage
	size := 0
	for _, call := range calls {
		size += len(call.Arguments)
		if size > 40<<10 || call.Name != p.tool() || call.ID == "" || seen[call.ID] {
			return empty, false
		}
		seen[call.ID] = true
		if p.display.Square {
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
	if p.attempted && (first.ID != p.call || first.Arguments != p.buf.String()) {
		return empty, false
	}
	var raw []byte
	if p.display.Square {
		raw, _ = json.Marshal(map[string]any{"strokes": strokes})
	} else {
		raw, _ = json.Marshal(map[string]any{"points": points})
	}
	first.Arguments = string(raw)
	if p.attempted {
		// The original first call matched its fragments above. Scene.Apply
		// also checks the actual cumulative prefix after normalization.
		p.buf.Reset()
		p.buf.Write(raw)
	}
	return first, true
}

// A complete provider call, with or without preceding deltas, is the sole
// source of the committed path. A preview can only be extended in place.
func (p *inkStream) finishDisplay(calls []llm.ToolCall) bool {
	if len(calls) == 0 {
		return !p.attempted
	}
	if len(calls) != 1 || calls[0].Name != realtime.AnnotateScreen || calls[0].ID == "" {
		return false
	}
	call := &calls[0]
	if len(call.Arguments) > 40<<10 || p.attempted && (p.invalid || call.ID != p.call || call.Arguments != p.buf.String()) {
		return false
	}
	if p.display.Square {
		paths, ok := contours(call.Arguments, true, 0)
		if !ok {
			return false
		}
		// A single-color response to the multicolor contract is often
		// just the first component. Never commit or announce it as a full edit.
		colors := make(map[string]bool)
		for _, path := range strings.Split(strings.Join(paths, " | "), " | ") {
			color, _, _ := strings.Cut(path, ":")
			colors[strings.TrimSuffix(color, "!")] = true
		}
		if len(colors) < 2 {
			return false
		}
		raw := call.Arguments
		path := strings.Join(paths, " | ")
		if p.connected {
			path, raw = attachSupports(*p.display, path, raw)
		}
		if !p.finishGeometry(call, path, "") {
			return false
		}
		p.contours = raw
		return true
	}
	var geometry struct {
		Points []string
		Text   string
	}
	fields := []string{"points"}
	if p.display.Tool == "text" {
		fields = append(fields, "text")
	}
	if !llm.DecodeProposal([]byte(call.Arguments), &geometry, fields...) || len(geometry.Points) == 0 || len(geometry.Points) > 3071 || p.display.Tool != "text" && len(geometry.Points) < 2 {
		return false
	}
	for _, point := range geometry.Points {
		if !pointItem(point) {
			return false
		}
	}
	raw := call.Arguments
	if !p.finishGeometry(call, strings.Join(geometry.Points, " "), geometry.Text) {
		return false
	}
	if p.display.Tool != "text" {
		p.contours = raw
	}
	return true
}

func (p *inkStream) finishGeometry(call *llm.ToolCall, path, text string) bool {
	u := *p.display
	u.Path, u.Text = path, text
	if p.attempted {
		u.Tool, u.Color, u.Width, u.Seq, u.Square = "", "", 0, p.seq, false
	}
	if !p.commit(call, inkPacket{Op: "ink", Ink: u}) {
		return false
	}
	p.pathDigest = sha256.Sum256([]byte(path))
	return true
}
