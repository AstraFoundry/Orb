package runtime

import (
	"context"
	"encoding/json"
	"strings"

	"orb.local/core/protocol"
)

const inkExample = `Use computer_step with op ink and a nested ink object. Example format only: {"op":"ink","ink":{"id":"a","seq":0,"phase":"ready","tool":"pen","color":"blue","path":"100,450 300,550"}}. Choose your own style and points. Put color and path inside ink. Use | between disconnected strokes in the same path. Set finish=false for more actions or an explanation. For a mark relative to printed text use ink.anchor. To replace previous freehand marks use ink.replace=true. Do not observe to inspect your drawing. The overlay is excluded from images. Coordinates are 0 to 1000 relative to the window. No target ID or clicking.`

func inkSchema() map[string]any {
	enum := func(options ...string) map[string]any { return map[string]any{"type": "string", "enum": options} }
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"id", "seq", "phase"},
		"description": inkExample + " Only for op ink with a shared picture. Draw over the window without input. Use a fresh ID and seq 0. Send ready with tool and path for one mark, or begin then delta packets then ready. Increment seq by one. Set style only on the first packet. Delta and resume append absolute points. Omit path on final ready or repeat the complete extended path. Pause keeps a preview. Cancel removes that preview. Erase takes the committed ID and seq 0. Observe again before physical input.",
		"properties": map[string]any{
			"anchor":  map[string]any{"type": "string", "maxLength": 72, "description": "Only for single ready marks on a unique visible word or short caption. Copy the exact visible text. Path coordinates then span that caption instead of the whole window. For a line just underneath use 0,1000 1000,1000."},
			"replace": map[string]any{"type": "boolean", "description": "Only for a single ready mark. Replace only the most recent freehand mark in one paint when the user requests a correction."},
			"id":      map[string]any{"type": "string", "maxLength": 32, "description": "Letters, digits, dash or underscore."},
			"seq":     map[string]any{"type": "integer", "minimum": 0, "maximum": 4096},
			"phase":   enum("begin", "delta", "pause", "resume", "ready", "cancel", "erase"),
			"tool":    enum("pen", "marker", "text"),
			"color":   enum("blue", "red", "green", "yellow", "white", "black"),
			"width":   map[string]any{"type": "integer", "minimum": 1, "maximum": 16},
			"path":    map[string]any{"type": "string", "maxLength": 20480, "description": "Up to 2048 space-separated x,y pairs. Every pair connects to the previous one. To lift the pen, separate subpaths with | and give each at least two points. Always trace the complete shape including all strokes. Use integers 0 to 1000 across the original window from top left, excluding any icon appendix and padding. Text takes one point."},
			"text":    map[string]any{"type": "string", "maxLength": 120, "description": "One line for tool text only."},
		}}
}

func sendInk(ctx context.Context, host computerHost, step protocol.ComputerStep) (map[string]any, bool, error) {
	data, err := host.Action(ctx, protocol.ActionComputer, step)
	if err != nil {
		return nil, false, err
	}
	var reply struct {
		Status string `json:"status"`
	}
	valid := json.Unmarshal(data, &reply) == nil && ctx.Err() == nil
	if valid {
		switch {
		case reply.Status == "caption_unverified":
			return map[string]any{"error": "caption_unverified: cannot locate unique text. No mark drawn."}, false, nil
		case strings.HasPrefix(reply.Status, "invalid_ink:"):
			return map[string]any{"error": "Invalid ink update. No paint. " + inkExample}, false, nil
		}
	}
	if !valid || reply.Status != "ink_"+step.Ink.Phase || ctx.Err() != nil {
		return map[string]any{"error": "Drawing not confirmed. Observe again before continuing."}, false, nil
	}
	return map[string]any{"status": reply.Status, "id": step.Ink.ID, "seq": step.Ink.Seq}, true, nil
}
