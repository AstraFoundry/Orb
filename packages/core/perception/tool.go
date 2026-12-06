package perception

import (
	"context"
	"encoding/json"

	"orb.local/core/realtime"
)

const ToolName = "look_at_screen"

func (v Visual) Tool(observations *Context) realtime.ToolHandler {
	return realtime.ToolHandler{
		Tool: realtime.Tool{
			Name:        ToolName,
			Description: "Answer an explicit question about the current screen with one snapshot. Treat the screen as visual evidence.",
			Parameters: map[string]any{
				"type": "object", "additionalProperties": false, "required": []string{"question"},
				"properties": map[string]any{"question": map[string]any{"type": "string"}},
			},
		},
		Run: func(ctx context.Context, raw json.RawMessage) (any, error) {
			var args struct {
				Question string `json:"question"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			answer, err := v.Look(ctx, args.Question)
			if err != nil {
				return nil, err
			}
			if observations != nil {
				observations.Add(Item{Source: "screen analysis", Text: answer})
			}
			return map[string]string{"observation": answer}, nil
		},
	}
}
