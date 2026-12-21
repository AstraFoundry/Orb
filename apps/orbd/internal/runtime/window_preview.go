package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"

	"orb.local/core/protocol"
)

// A missing, expired or oversized preview leaves accessibility available.
// Keep images off the JSON tool channel and out of conversation history.
func windowPreview(parent context.Context, host computerHost, frame string) []byte {
	data, _ := previewReport(parent, host, frame)
	return data
}

func previewReport(parent context.Context, host computerHost, frame string) ([]byte, string) {
	ctx, cancel := context.WithTimeout(parent, protocol.HostActionTimeout(protocol.ActionWindowPreview))
	defer cancel()
	raw, err := host.Action(ctx, protocol.ActionWindowPreview, protocol.WindowPreview{Frame: frame})
	var snapshot protocol.ScreenSnapshot
	if err != nil || len(raw) > 3<<20 || json.Unmarshal(raw, &snapshot) != nil || len(snapshot.Image) > 2<<20 {
		return nil, "invalid_image"
	}
	if len(snapshot.Image) == 0 {
		return nil, snapshot.Reason
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(snapshot.Image))
	if err != nil || cfg.Width < 1 || cfg.Width > 1280 || cfg.Height < 1 || cfg.Height > 1280 || ctx.Err() != nil {
		return nil, "invalid_image"
	}
	return snapshot.Image, "available"
}

// A number read from the picture need not be an accessibility ID. Require
// independent label agreement before a mark or input. Never retarget.
func matchesLabeledTargets(raw json.RawMessage, p protocol.ComputerStep, items []json.RawMessage) bool {
	if p.VisibleText != "" {
		var labels struct {
			Target string `json:"target_label"`
			To     string `json:"to_label"`
		}
		return p.CaptionMark() && json.Unmarshal(raw, &labels) == nil && labels.Target == "" && labels.To == ""
	}
	switch p.Op {
	case "highlight", "circle", "arrow", "note", "click", "double_click", "right_click", "drag", "scroll_down", "scroll_up":
		if p.Target == 0 || p.Op == "drag" && p.To == 0 {
			return false
		}
	}
	if p.Target == 0 && p.To == 0 {
		return true
	}
	var labels struct {
		Target string `json:"target_label"`
		To     string `json:"to_label"`
	}
	if json.Unmarshal(raw, &labels) != nil {
		return false
	}
	matches := func(id int, label string) bool {
		if id == 0 {
			return true
		}
		var item observedField
		return id > 0 && id <= len(items) && json.Unmarshal(items[id-1], &item) == nil && item.ID == id && label != "" && label == item.Label
	}
	return matches(p.Target, labels.Target) && matches(p.To, labels.To)
}

// On a rejected proposal, expose the same observation using the names
// the next call must supply. Leave the canonical items, validation and
// frame untouched. Never select an alternative on the model's behalf.
func retryTargets(items []json.RawMessage, op string) map[string]any {
	note := "No action taken. Match target_label exactly. Choose the intended item again and copy both target and target_label from that item in this list. Only use a visible label from this list. Do not guess. Observe again if missing."
	if op == "highlight" || op == "circle" || op == "arrow" {
		note += " For a visible caption missing from this list use visible_text alone without target or target_label."
	}
	if op == "drag" {
		note += " For the destination copy its target into to and its target_label into to_label."
	}
	targets := make([]map[string]json.RawMessage, 0, len(items))
	for i, raw := range items {
		var id int
		var label string
		var item map[string]json.RawMessage
		if json.Unmarshal(raw, &item) != nil || json.Unmarshal(item["id"], &id) != nil || id != i+1 || json.Unmarshal(item["label"], &label) != nil || label == "" {
			continue
		}
		item["target"], item["target_label"] = item["id"], item["label"]
		delete(item, "id")
		delete(item, "label")
		targets = append(targets, item)
	}
	return map[string]any{"error": note, "items": targets}
}
