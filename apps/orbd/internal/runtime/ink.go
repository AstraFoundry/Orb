package runtime

import (
	"context"
	"encoding/json"
	"strings"

	"orb.local/core/ink"
	"orb.local/core/llm"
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
			"color":   enum(ink.Colors()...),
			"width":   map[string]any{"type": "integer", "minimum": 1, "maximum": 16},
			"path":    map[string]any{"type": "string", "maxLength": 20480, "description": "Up to 2048 space-separated x,y pairs. Every pair connects to the previous one. To lift the pen, separate subpaths with | and give each at least two points. Always trace the complete shape including all strokes. Use integers 0 to 1000 across the original window from top left, excluding any icon appendix and padding. Text takes one point."},
			"text":    map[string]any{"type": "string", "maxLength": 120, "description": "One line for tool text only."},
		}}
}

func sendInk(ctx context.Context, host computerHost, step protocol.ComputerStep) (map[string]any, bool, error) {
	step.VerifyInk = step.Op == protocol.DisplayInk && step.Ink != nil && step.Ink.Phase == "ready"
	data, err := host.Action(ctx, protocol.ActionComputer, step)
	if err != nil {
		return nil, false, err
	}
	var reply struct {
		Status     string `json:"status"`
		Projection string `json:"projection"`
		Translated bool   `json:"translated"`
		Retired    bool   `json:"retired"`
	}
	// The synchronous DisplayBoard reply has a status and optional
	// timing. A legacy host that cannot attest to a requested transition
	// cannot supply a successful movement or correction receipt.
	var valid bool
	if step.Op == protocol.DisplayInk {
		valid = llm.DecodeProposal(data, &reply, "status", "timing", "translated", "retired", "projection")
	} else {
		valid = json.Unmarshal(data, &reply) == nil
	}
	valid = valid && ctx.Err() == nil
	if valid {
		switch {
		case reply.Status == "caption_unverified":
			return map[string]any{"error": "caption_unverified: cannot locate unique text. No mark drawn."}, false, nil
		case strings.HasPrefix(reply.Status, "invalid_ink:"):
			return map[string]any{"error": "Invalid ink update. No paint. " + inkExample}, false, nil
		}
	}
	if !valid || reply.Status != "ink_"+step.Ink.Phase || ctx.Err() != nil ||
		reply.Translated != step.TranslateInk || reply.Retired != (step.RetireInk != "") {
		if step.Op == protocol.DisplayInk {
			return displayFailure(reply.Status), false, nil
		}
		return map[string]any{"error": "Drawing not confirmed. Observe again before continuing."}, false, nil
	}
	out := map[string]any{"status": reply.Status, "id": step.Ink.ID, "seq": step.Ink.Seq}
	if step.VerifyInk {
		if len(reply.Projection) != 64 || strings.Trim(reply.Projection, "0123456789abcdef") != "" {
			return displayFailure("display_unconfirmed"), false, nil
		}
		out["projection"] = reply.Projection
	} else if reply.Projection != "" {
		return displayFailure("display_unconfirmed"), false, nil
	}
	return out, true, nil
}

// Display handles are local to this turn and never returned to the provider.
func beginDisplay(ctx context.Context, host computerHost) (string, error) {
	frame, _, err := openDisplay(ctx, host, "")
	return frame, err
}

// For additions, bind the frame to the continued layer at begin. PriorInk
// on an ink packet would instead select that layer for replacement.
func openDisplay(ctx context.Context, host computerHost, base string) (string, string, error) {
	data, err := host.Action(ctx, protocol.ActionComputer, protocol.ComputerStep{Op: protocol.DisplayBegin, PriorInk: base})
	if err != nil {
		return "", "", err
	}
	var reply struct{ Status, Frame string }
	if !llm.DecodeProposal(data, &reply, "status", "frame", "timing") || ctx.Err() != nil {
		return "", "", nil
	}
	if reply.Status != "canvas" {
		return "", reply.Status, nil
	}
	return reply.Frame, reply.Status, nil
}

func clearDisplay(ctx context.Context, host computerHost, frame string) (any, error) {
	data, err := host.Action(ctx, protocol.ActionComputer, protocol.ComputerStep{Op: protocol.DisplayClear, Frame: frame})
	if err != nil {
		return nil, err
	}
	var reply struct{ Status string }
	if !llm.DecodeProposal(data, &reply, "status", "timing") || reply.Status != "cleared" || ctx.Err() != nil {
		return displayFailure(reply.Status), nil
	}
	return map[string]string{"status": "cleared"}, nil
}

// Never surface arbitrary host output or suggest a screenshot to repair ink.
func displayFailure(status string) map[string]any {
	code, _, _ := strings.Cut(status, ":")
	switch code {
	case "display_changed", "display_disabled":
	default:
		code = "display_unconfirmed"
	}
	return map[string]any{"error": code + ": canvas update not confirmed. Stop without repeating."}
}

// Only a label explicitly mentioned by this user turn reaches the host.
// The host returns no image, coordinates, control IDs or other window data.
func circleDisplay(ctx context.Context, host computerHost, label string, window bool) (any, error) {
	token, err := beginDisplay(ctx, host)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return map[string]string{"error": "display_unavailable: no canvas available"}, nil
	}
	op := protocol.DisplayCircle
	if window {
		op = protocol.DisplayWindow
	}
	data, err := host.Action(ctx, protocol.ActionComputer, protocol.ComputerStep{Op: op, Frame: token, VisibleText: label})
	if err != nil {
		return nil, err
	}
	var receipt struct{ Status string }
	if json.Unmarshal(data, &receipt) != nil || ctx.Err() != nil {
		return displayFailure(""), nil
	}
	switch receipt.Status {
	case "highlighted":
		return map[string]any{"status": "highlighted", "finish": true}, nil
	case "display_missing":
		return map[string]string{"error": "display_missing: no exact visible match verified on the main screen. No ring drawn."}, nil
	case "display_ambiguous":
		return map[string]string{"error": "display_ambiguous: more than one possible match. No ring drawn."}, nil
	case "display_unavailable":
		return map[string]string{"error": "display_unavailable: the display could not be inspected. No ring drawn."}, nil
	default:
		return displayFailure(receipt.Status), nil
	}
}
