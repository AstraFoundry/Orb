package cascade

import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"orb.local/core/llm"
	"orb.local/core/protocol"
)

// Like Skydive's uncertain dispatch, preserve a reason to refuse a replay,
// never an executable command. Control numbers are replaced on each read.
func desktopFingerprint(call llm.ToolCall) [32]byte {
	var step protocol.ComputerStep
	if call.Name != "computer_step" || json.Unmarshal([]byte(call.Arguments), &step) != nil || step.Op == "" {
		return [32]byte{}
	}
	switch step.Op {
	case "observe", "prime", "stop":
		return [32]byte{}
	case "replace", "type":
		return editFingerprint(step.Text)
	case "key":
		return sha256.Sum256([]byte("key\x00" + step.Key))
	default:
		return sha256.Sum256([]byte(step.Op))
	}
}

func editFingerprint(text string) [32]byte {
	return sha256.Sum256([]byte("edit\x00" + text))
}

// An interrupted review may have already taken effect. Require a matched
// fresh observation before any new input. Neither renumbering controls nor
// changing type to replace makes a repeat safe.
func (r *response) unsafeResume(turn []llm.Message, call llm.ToolCall) bool {
	d := r.previousTask
	if !r.following || d.Progress != "delivery_unknown" || call.Name != "computer_step" {
		return false
	}
	var step protocol.ComputerStep
	if json.Unmarshal([]byte(call.Arguments), &step) != nil {
		return true
	}
	if step.Op == "observe" || step.Op == "stop" {
		return false
	}
	if d.replay == ([32]byte{}) || desktopFingerprint(call) == d.replay {
		return true
	}
	// Later inputs still face the replay check above, even if another
	// reviewed action has already established a fresh frame.
	if r.task.Progress != "delivery_unknown" {
		return false
	}
	read, status, ok := lastView(turn)
	if !ok || status != "observed" || !singleRead([]llm.ToolCall{read}) || d.surface != 0 && r.observed.Surface.Load() != d.surface {
		return true
	}
	var view struct {
		App   string
		Items []struct {
			ID                 int
			Focused, Truncated bool
			Value              string
		}
	}
	if json.Unmarshal([]byte(turn[len(turn)-1].Content), &view) != nil || view.App == "" || view.App != d.App {
		return true
	}
	if step.Op != "type" && step.Op != "replace" && !(step.Op == "key" && step.Key == "return") {
		return false
	}
	for _, item := range view.Items {
		if !item.Focused || step.Target != 0 && step.Target != item.ID {
			continue
		}
		if item.Truncated {
			return true
		}
		switch step.Op {
		case "key":
			return editFingerprint(item.Value) == d.replay
		case "type":
			return item.Value != ""
		case "replace":
			return step.Old == "" || !strings.Contains(item.Value, step.Old) || item.Value == step.Text
		}
	}
	return true
}
