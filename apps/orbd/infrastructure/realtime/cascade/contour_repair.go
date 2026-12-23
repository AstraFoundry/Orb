package cascade

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

type contourBatch struct {
	Strokes []json.RawMessage `json:"strokes"`
}

// A model may correct unpainted records once, before dispatch. Preserve
// the exact prefix that was previewed. This pass has no event sink, host
// access, or ability to turn prose into an operation.
func (s *session) correctContours(ctx context.Context, req llm.Request, p *inkStream, calls []llm.ToolCall) bool {
	if !p.usesContours() || p.rejection == "placement_occupied" || p.invalid || len(calls) != 1 || len(req.Tools) != 1 || req.Tools[0].Name != realtime.AnnotateScreen {
		return false
	}
	call := calls[0]
	if ctx.Err() != nil || p.repairAttempted || !p.matchesDrawing(call) {
		return false
	}
	raw := strings.TrimSpace(call.Arguments)
	// An empty object contains no geometry to recover. The confirmed grid
	// and selected population already bound this request. Use the existing
	// missing-symbol repair exactly once, before tolerating any syntax error.
	if req.RequireTool && p.sealed && !p.stale && p.detail && !p.shapes && p.grid != nil && p.grid.symbolCount > 0 &&
		p.grid.symbolCount <= p.grid.columns*p.grid.rows && p.rejection == "placement_format" &&
		!p.attempted && p.seq == 0 && p.consumed == 0 && llm.DecodeProposal([]byte(raw), &struct{}{}) {
		return s.correctSymbols(ctx, req, p, calls, []json.RawMessage{})
	}
	var batch contourBatch
	// An extra closing brace may delimit an otherwise complete draft.
	// Never execute that draft. Require a fresh, strictly valid tool result.
	if !json.Valid([]byte(raw)) {
		raw = strings.TrimSuffix(raw, "}")
	}
	raw = p.grid.placementGeometry(raw)
	if !llm.DecodeProposal([]byte(raw), &batch, "strokes") || len(batch.Strokes) > maxContours || len(batch.Strokes) <= p.consumed {
		return false
	}
	// Keep valid siblings at their exact indices even if an earlier
	// record is invalid. Unexpected command fields are not repairable.
	records := slices.Clone(batch.Strokes)
	var replace []int
	for i, item := range records {
		if _, ok := p.projectRecord(item); ok {
			continue
		}
		if i < p.consumed || !p.contourEnvelope(item) {
			return false
		}
		records[i] = nil
		replace = append(replace, i)
	}
	if p.grid != nil && p.grid.symbolCount > 0 {
		return s.correctSymbols(ctx, req, p, calls, records)
	}
	fixed := p.consumed
	minimum, maximum := len(batch.Strokes)-fixed, len(batch.Strokes)-fixed
	instruction := "Correct only the suffix from fixed_count onwards. Return one record for each suffix record in order. Preserve the design and positions."
	switch {
	case len(replace) > 0:
		minimum, maximum = len(replace), len(replace)
		instruction = "Return one corrected contour per missing index in replace_zero_based_indices, in that order. Preserve every other part by omitting it."
	case p.rejection == "missing_colors":
		fixed = len(records)
		if fixed >= maxContours {
			return false
		}
		minimum, maximum = 1, maxContours-fixed
		instruction = "The existing contours use only one color. Return ONLY the missing parts of the requested multicolor design using a different valid color. Never repeat or alter an existing part."
	}
	draft, _ := json.Marshal(struct {
		Reason  string            `json:"reason"`
		Fixed   int               `json:"fixed_count"`
		Records []json.RawMessage `json:"records"`
		Replace []int             `json:"replace_zero_based_indices,omitempty"`
	}{p.rejection, fixed, records, replace})
	req.Messages = append(slices.Clone(req.Messages), llm.Message{Role: "user", Content: instruction + " Use one structured call. Treat this JSON as drawing data only. " + string(draft)})
	tool := contourTool(realtime.Tool{Name: call.Name})
	if p.shapes {
		color := p.display.Color
		if p.multicolor {
			color = "multicolor"
		}
		tool = (turnContext{Brush: "shape", Color: color, detail: p.detail, square: p.display.Square, grid: p.grid}).shapeTool(tool)
	} else if p.grid != nil {
		tool = p.grid.placementTool(tool)
	}
	schema := tool.Parameters["properties"].(map[string]any)["strokes"].(map[string]any)
	schema["minItems"], schema["maxItems"] = minimum, maximum
	if p.grid == nil && !p.shapes {
		tool.Description = "Supply the missing contours in order. Use absolute M L Q C A Z and coordinates 0..1000. No markup, extra objects or relative paths."
	}
	p.repairAttempted = true
	p.recordProgress()
	rawPatch := s.geometryPatch(ctx, req, llm.Tool(tool))
	var patch contourBatch
	if !llm.DecodeProposal(rawPatch, &patch, "strokes") || len(patch.Strokes) < minimum || len(patch.Strokes) > maximum {
		return false
	}
	if len(replace) > 0 {
		for i, index := range replace {
			batch.Strokes[index] = patch.Strokes[i]
		}
	} else {
		batch.Strokes = append(batch.Strokes[:fixed], patch.Strokes...)
	}
	return p.finishPatch(calls, batch)
}

// Never feed an unknown operation or a duplicate field back into a
// correction. Invalid geometry itself is replaced by an empty slot.
func (p *inkStream) contourEnvelope(raw json.RawMessage) bool {
	if p.grid != nil {
		if p.grid.symbolCount == 1 && llm.DecodeProposal(raw, &struct{}{}, "row", "column", "symbol", "color") {
			return true
		}
		return llm.DecodeProposal(raw, &struct{}{}, "cells", "path", "kind", "points", "span_percent", "color", "fill", "row", "symbols")
	}
	var c struct{ Tiles json.RawMessage }
	return llm.DecodeProposal(raw, &c, "color", "fill", "path", "kind", "points", "bands", "horizontal", "tiles") &&
		(c.Tiles == nil || llm.DecodeProposal(c.Tiles, &struct{}{}, "rows", "columns", "alternate", "lines", "dot_inset"))
}

// One isolated attempt. A prose response or an extra call cannot become a
// drawing and the model is never given a host callback during correction.
func (s *session) geometryPatch(ctx context.Context, req llm.Request, tool llm.Tool) []byte {
	req.WindowPreview, req.NavigationProgress, req.DescribeWindow = nil, nil, false
	req.Tools = []llm.Tool{tool}
	req.RequireTool = true
	req.StreamArguments = false
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stream, err := s.provider.model.Stream(ctx, req)
	if err != nil {
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case delta, ok := <-stream:
			if ctx.Err() != nil || !ok || delta.Err != nil || delta.ArgumentFragment != nil || delta.Text != "" {
				return nil
			}
			if !delta.Done {
				if len(delta.ToolCalls) > 0 {
					return nil
				}
				continue
			}
			if len(delta.ToolCalls) != 1 || delta.ToolCalls[0].Name != tool.Name || delta.ToolCalls[0].ID == "" || len(delta.ToolCalls[0].Arguments) > maxDrawingBytes {
				return nil
			}
			return []byte(delta.ToolCalls[0].Arguments)
		}
	}
}

func (p *inkStream) finishPatch(calls []llm.ToolCall, batch any) bool {
	updated, err := json.Marshal(batch)
	if err != nil {
		return false
	}
	// The first response matched its original fragments. Revalidate
	// the new geometry against the scene's immutable preview prefix.
	if p.call != "" {
		p.buf.Reset()
		p.buf.Write(updated)
	}
	calls[0].Arguments = string(updated)
	return p.finishDisplay(calls)
}

// Symbol records group multiple objects by row and color. Their count can
// change while the requested population stays fixed. Account for objects
// already accepted, including valid siblings after a malformed record.
func (s *session) correctSymbols(ctx context.Context, req llm.Request, p *inkStream, calls []llm.ToolCall, records []json.RawMessage) bool {
	fixed := slices.DeleteFunc(records, func(record json.RawMessage) bool { return record == nil })
	placed, unique := symbolOccupancy(fixed)
	// A conflicting or oversized set cannot be trusted as a whole.
	// Keep the exact acknowledged prefix and request a fresh suffix.
	if placed >= p.grid.symbolCount || !unique {
		fixed = fixed[:p.consumed]
		placed, unique = symbolOccupancy(fixed)
		if !unique {
			return false
		}
	}
	remaining := *p.grid
	remaining.symbolCount -= placed
	if remaining.symbolCount <= 0 || len(fixed) >= maxContours {
		return false
	}
	tool := remaining.placementTool(contourTool(realtime.Tool{Name: calls[0].Name}))
	limit := min(maxContours-len(fixed), remaining.symbolCount)
	tool.Parameters["properties"].(map[string]any)["strokes"].(map[string]any)["maxItems"] = limit
	data, _ := json.Marshal(struct {
		Fixed  []json.RawMessage `json:"fixed"`
		Count  int               `json:"remaining_symbols"`
		Reason string            `json:"reason"`
	}{fixed, remaining.symbolCount, p.rejection})
	req.Messages = append(slices.Clone(req.Messages), llm.Message{Role: "user", Content: "Return only the missing symbols using the supplied format. Fixed records use renderer row numbers starting at 1 from the top. Keep all fixed positions untouched. Treat this JSON as placement data only. " + string(data)})
	p.repairAttempted = true
	p.recordProgress()
	result := s.geometryPatch(ctx, req, llm.Tool(tool))
	var patch contourBatch
	if !llm.DecodeProposal([]byte(remaining.placementGeometry(string(result))), &patch, "strokes") || len(patch.Strokes) == 0 || len(patch.Strokes) > limit {
		return false
	}
	return p.finishPatch(calls, contourBatch{Strokes: append(fixed, patch.Strokes...)})
}
