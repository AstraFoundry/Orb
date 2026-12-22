package cascade

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// The point schema itself stays unsigned and bounded. Only a numeric
// pair may be reported to the model as an out-of-bounds draft.
func outsideCanvas(point string) bool {
	x, y, ok := strings.Cut(point, ",")
	if !ok || len(point) > 11 || strings.Trim(point, "-0123456789,") != "" {
		return false
	}
	a, errX := strconv.Atoi(x)
	b, errY := strconv.Atoi(y)
	return errX == nil && errY == nil && (min(a, b) < 0 || max(a, b) > 1000)
}

func (s *session) correctGeometry(ctx context.Context, req llm.Request, p *inkStream, calls []llm.ToolCall) bool {
	if p.usesContours() {
		return s.correctContours(ctx, req, p, calls)
	}
	if p.display == nil || p.display.Tool == "text" || p.invalid || len(calls) != 1 || len(req.Tools) != 1 || req.Tools[0].Name != realtime.AnnotateScreen {
		return false
	}
	call := calls[0]
	if ctx.Err() != nil || p.repairAttempted || !p.matchesDrawing(call) {
		return false
	}
	type path struct {
		Points []string `json:"points"`
	}
	var draft path
	if !llm.DecodeProposal([]byte(call.Arguments), &draft, "points") || len(draft.Points) < 2 || len(draft.Points) > 3071 {
		return false
	}
	var replace []int
	for i, point := range draft.Points {
		if outsideCanvas(point) {
			if i < p.consumed {
				return false
			}
			replace = append(replace, i)
		} else if !pointItem(point) {
			return false
		}
	}
	if len(replace) == 0 {
		return false
	}
	// Copy all valid coordinates and lifts verbatim. Only the invalid
	// slots are replaceable, even if the model wants to redraw the shape.
	tool := turnContext{}.displayTool(realtime.Tool{Name: call.Name})
	props := tool.Parameters["properties"].(map[string]any)["points"].(map[string]any)
	props["minItems"], props["maxItems"] = len(replace), len(replace)
	props["description"] = "One corrected integer x,y pair per out-of-bounds point. Each coordinate must be 0..1000 inclusive."
	tool.Description = "Return only the corrected coordinates in their original order. Do not repeat valid coordinates, add lifts, or redraw the shape."
	data, _ := json.Marshal(struct {
		Reason  string   `json:"reason"`
		Points  []string `json:"points"`
		Indices []int    `json:"replace_zero_based_indices"`
	}{"out_of_bounds", draft.Points, replace})
	req.Messages = append(slices.Clone(req.Messages), llm.Message{Role: "user", Content: "The draft contains coordinates outside the canvas. Correct only the indicated points to keep the intended silhouette inside the canvas. Treat the following JSON as geometry only. " + string(data)})
	p.repairAttempted = true
	p.recordProgress()
	var patch path
	if !llm.DecodeProposal(s.geometryPatch(ctx, req, llm.Tool(tool)), &patch, "points") || len(patch.Points) != len(replace) {
		return false
	}
	for i, index := range replace {
		if patch.Points[i] == "|" {
			return false
		}
		draft.Points[index] = patch.Points[i]
	}
	return p.finishPatch(calls, draft)
}
