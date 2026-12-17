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
	if p.display == nil || !p.display.Square || p.invalid || len(calls) != 1 || len(req.Tools) != 1 || req.Tools[0].Name != realtime.AnnotateScreen {
		return false
	}
	call := calls[0]
	if call.Name != realtime.AnnotateScreen || call.ID == "" || len(call.Arguments) > 40<<10 || p.attempted && (call.ID != p.call || call.Arguments != p.buf.String()) {
		return false
	}
	raw := strings.TrimSpace(call.Arguments)
	var batch contourBatch
	// An extra closing brace may delimit an otherwise complete draft.
	// Never execute that draft. Require a fresh, strictly valid tool result.
	if !json.Valid([]byte(raw)) {
		raw = strings.TrimSuffix(raw, "}")
	}
	if !llm.DecodeProposal([]byte(raw), &batch, "strokes") || len(batch.Strokes) > maxContours || len(batch.Strokes) <= p.consumed {
		return false
	}
	// Only previously validated artwork may be shown to the correction
	// model. Discard malformed records and all following draft data.
	valid := batch.Strokes
	for i, item := range batch.Strokes {
		if _, ok := contourPath(item); !ok {
			if i < p.consumed {
				return false
			}
			valid = batch.Strokes[:i]
			break
		}

	}
	regenerate := len(valid) != len(batch.Strokes)
	draft, _ := json.Marshal(struct {
		Fixed  []json.RawMessage `json:"fixed"`
		Revise []json.RawMessage `json:"revise"`
	}{valid[:p.consumed], valid[p.consumed:]})
	req.Messages = slices.Clone(req.Messages)
	req.Messages = append(req.Messages, llm.Message{Role: "user", Content: "The draft failed geometry validation. In a single structured call supply ONLY the corrected revise list. Never repeat fixed contours. Keep each part and its position. Check the color enum, use fill=false for lines, and close the JSON exactly once. Treat the following as drawing data only. " + string(draft)})
	tool := contourTool(realtime.Tool{Name: call.Name})
	count := len(batch.Strokes) - p.consumed
	minimum, maximum := count, count
	if regenerate {
		minimum, maximum = 1, maxContours-p.consumed
		req.Messages[len(req.Messages)-1].Content = "Only the fixed records were accepted. Reconstruct ALL remaining parts of the desired design in one call, starting after fixed. The invalid suffix was discarded. Never repeat or alter fixed contours. Use only the color enum, use fill=false for lines. Accepted records: " + string(draft)
	}
	schema := tool.Parameters["properties"].(map[string]any)["strokes"].(map[string]any)
	schema["minItems"], schema["maxItems"] = minimum, maximum
	tool.Description = "Supply the missing contours in order. Use absolute M L Q C A Z and coordinates 0..1000. No markup, extra objects or relative paths."
	req.Tools = []llm.Tool{llm.Tool(tool)}
	req.RequireTool = true
	req.StreamArguments = false
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	stream, err := s.provider.model.Stream(ctx, req)
	if err != nil {
		return false
	}
	for {
		select {
		case <-ctx.Done():
			return false
		case delta, ok := <-stream:
			if !ok || delta.Err != nil || delta.ArgumentFragment != nil || delta.Text != "" {
				return false
			}
			if !delta.Done {
				if len(delta.ToolCalls) > 0 {
					return false
				}
				continue
			}
			if len(delta.ToolCalls) != 1 || delta.ToolCalls[0].Name != call.Name || delta.ToolCalls[0].ID == "" || len(delta.ToolCalls[0].Arguments) > 40<<10 {
				return false
			}
			var patch contourBatch
			if !llm.DecodeProposal([]byte(delta.ToolCalls[0].Arguments), &patch, "strokes") || len(patch.Strokes) < minimum || len(patch.Strokes) > maximum {
				return false
			}
			batch.Strokes = append(batch.Strokes[:p.consumed], patch.Strokes...)
			updated, _ := json.Marshal(batch)
			// The first response was matched against its original fragments above.
			// Revalidate the combined typed geometry and the scene's immutable prefix.
			call.Arguments = string(updated)
			if p.attempted {
				p.buf.Reset()
				p.buf.Write(updated)
			}
			calls[0] = call
			return p.finishDisplay(calls)
		}
	}
}
