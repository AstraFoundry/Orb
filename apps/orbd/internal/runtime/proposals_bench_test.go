//go:build linux && orbqta && orbbench

package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/realtime"
)

// A refusal can occur before dispatch. Never retain arbitrary operation
// names, model arguments, screen contents or error text in this diagnostic.
type proposalIssue struct {
	Op          string `json:"op"`
	Reason      string `json:"reason"`
	Label       bool   `json:"label,omitempty"`
	Destination bool   `json:"destination,omitempty"`
}

func proposalProblem(input json.RawMessage, output any) (proposalIssue, bool) {
	var reason string
	switch x := output.(type) {
	case map[string]string:
		reason = x["error"]
		if reason == "" && x["status"] == "invalid_step" {
			reason = "invalid_step"
		}
	case map[string]any:
		reason, _ = x["error"].(string)
	}
	if reason == "" {
		return proposalIssue{}, false
	}
	var req struct {
		Op          string
		TargetLabel string `json:"target_label"`
		To          int
	}
	_ = json.Unmarshal(input, &req)
	switch req.Op {
	case "ink", "clear", "highlight", "circle", "arrow", "note", "click", "double_click", "drag", "key", "observe", "type", "replace", "scroll_down", "scroll_up", "select_text", "right_click":
	default:
		req.Op = "other"
	}
	code := "other"
	for _, item := range []struct{ prefix, category string }{
		{"Use ink alone", "mixed_ink"},
		{"Drawing requires", "ink_image"},
		{"Missing ink", "ink_object"},
		{"Invalid ink", "ink_format"},
		{"Drawing not confirmed", "ink_unconfirmed"},
		{"Guidance only", "guidance_only"},
		{"No action taken. Match target_label", "label_mismatch"},
		{"target_unverified:", "target_limit"},
		{"No selection.", "selection"},
		{"button_unverified", "unverified"},
		{"No text entered", "field"},
		{"No input sent. Edit a single", "multiline"},
		{"No input sent. Copy one unique", "span_mismatch"},
		{"No input sent. This replacement fits", "line_length"},
		{"save_not_requested:", "save_not_requested"},
		{"invalid_step_limit:", "invalid_limit"},
		{"An unlabeled icon", "missing_image"},
		{"Repeat blocked.", "repeat"},
		{"repeated_input", "repeat_limit"},
		{"Missing op", "missing_op"},
		{"invalid_step", "invalid"},
		{"screen_changed", "stale"},
		{"Changing window.", "unstable"},
		{"window_changed_after_input", "lost_view"},
		{"no_accessible_window", "no_view"},
		{"Nothing happened", "missing_frame"},
		{"No further action", "stopped"},
		{"Read-only", "read_only"},
	} {
		if strings.HasPrefix(reason, item.prefix) {
			code = item.category
			break
		}
	}
	return proposalIssue{Op: req.Op, Reason: code, Label: req.TargetLabel != "", Destination: req.To > 0}, true
}

func (e *exercise) traceTool(tool realtime.ToolHandler) realtime.ToolHandler {
	run := tool.Run
	tool.Run = func(ctx context.Context, raw json.RawMessage) (any, error) {
		result, err := run(ctx, raw)
		if item, ok := proposalProblem(raw, result); ok {
			e.mu.Lock()
			e.issues = append(e.issues, item)
			e.mu.Unlock()
		}
		return result, err
	}
	return tool
}

func TestProposalReportOmitsUntrustedText(t *testing.T) {
	data := json.RawMessage(`{"op":"untrusted", "target_label":"hidden", "text":"private","to":4}`)
	x, ok := proposalProblem(data, map[string]any{"error": "No action taken. Match target_label hidden", "items": "secret"})
	if !ok || x != (proposalIssue{"other", "label_mismatch", true, true}) {
		t.Fatal(x, ok)
	}
	if _, stop := proposalProblem(data, map[string]string{"status": "observed"}); stop {
		t.Fatal("observation counted as issue")
	}
}

func TestRejectedDocumentProposals(t *testing.T) {
	for _, x := range []struct{ old, text, want string }{
		{"a", "a\nx", "multiline"},
		{"z", "b", "span_mismatch"},
		{"a", strings.Repeat("x", 121), "line_length"},
	} {
		hint := lineHint("a\nb", x.old, x.text)
		item, ok := proposalProblem(json.RawMessage(`{"op":"replace"}`), map[string]any{"error": hint})
		if !ok || item.Reason != x.want || item.Op != "replace" {
			t.Fatal(item, ok)
		}
	}
}
