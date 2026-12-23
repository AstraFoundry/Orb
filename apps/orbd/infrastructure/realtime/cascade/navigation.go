package cascade

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"strings"
	"sync/atomic"

	"orb.local/core/llm"
	"orb.local/core/protocol"
)

// A provider can decline either preview. Never capture extra frames to
// establish change. Keep just a digest for the immediately preceding request
// in this response. A late callback has its own slot, never the next one's.
type windowHistory struct {
	key   string
	count int
	last  *atomic.Pointer[[sha256.Size]byte]
}

func (h *windowHistory) track(req *llm.Request) func() int {
	get := req.WindowPreview
	if get == nil {
		*h = windowHistory{}
		return nil
	}
	key := navigationKey(req.Messages)
	if key != "" && key == h.key {
		h.count++
	} else {
		h.key, h.count = key, 1
	}
	previous := h.last
	current := new(atomic.Pointer[[sha256.Size]byte])
	h.last = current
	req.WindowPreview = func(ctx context.Context) []byte {
		image := get(ctx)
		if len(image) > 0 && ctx.Err() == nil {
			digest := sha256.Sum256(image)
			current.CompareAndSwap(nil, &digest)
		}
		return image
	}
	if previous == nil || key == "" {
		return nil
	}
	before := previous.Load()
	if before == nil {
		return nil
	}
	count := h.count
	return func() int {
		after := current.Load()
		if after != nil && *before != *after {
			return count
		}
		return 0
	}
}

// Only a single matched, delivered navigation key on the same window
// qualifies. A new observation, a click or a write cannot inherit this.
func navigationKey(messages []llm.Message) string {
	call, status, ok := lastView(messages)
	if !ok || (status != protocol.InputDelivered && !strings.HasPrefix(status, "input_delivered but no visible change")) {
		return ""
	}
	var args struct{ Op, Key string }
	if json.Unmarshal([]byte(call.Arguments), &args) != nil || args.Op != "key" {
		return ""
	}
	if protocol.NavigationKey(args.Key) {
		return args.Key
	}
	return ""
}

// A different JPEG may be just a moving cursor. A matched preview
// permits review of a visual description only, never proof of an effect.
func navigationReadback(messages []llm.Message, progress func() int) bool {
	return progress != nil && progress() > 0 && navigationKey(messages) != ""
}

// Match the host's editable AX roles. Prefer the native search markers.
// Never match by interpreting a label or the user's choice of language.
type fieldEvidence struct {
	ID                           int
	Role, Value, Label           string
	Focused, Truncated, Disabled bool
	ReadOnly                     bool `json:"read_only"`
	KeyboardInput                bool `json:"keyboard_input"`
	VisualOnly                   bool `json:"visual_only"`
	Search                       bool `json:"search_field"`
	Address                      bool `json:"address_bar"`
}

func (f fieldEvidence) eligible(query bool) bool {
	if f.ID <= 0 || f.Disabled || f.ReadOnly || f.VisualOnly || query && !(f.Search || f.Address) {
		return false
	}
	switch f.Role {
	case "AXTextField", "AXTextArea", "AXComboBox", "AXSpinButton":
		return true
	case "":
		return f.Search || f.Address
	}
	return false
}

// A field-only turn permits observation, focusing a field and editing it.
// Other activation gestures could submit the form just as Return can.
// This guard only vetoes proposals. The host still validates actual input.
func (c turnContext) conflictsWithField(turn []llm.Message, call llm.ToolCall) bool {
	fieldOnly, query := c.Finish == "field", c.Search != ""
	if call.Name != "computer_step" || c.Mode != "control" || !fieldOnly && !query {
		return false
	}
	var step protocol.ComputerStep
	if json.Unmarshal([]byte(call.Arguments), &step) != nil {
		return true
	}
	switch step.Op {
	case "observe", "stop":
		return false
	case "key":
		if fieldOnly {
			return step.Key != "tab" && step.Key != "shift_tab" && step.Key != "address_bar"
		}
		if step.Key != "return" {
			return false
		}
	case "type", "replace":
		if query && step.Text != c.Search {
			return true
		}
	case "click":
		if !fieldOnly {
			return false
		}
		if step.Target <= 0 || step.Text != "" || step.To != 0 {
			return true
		}
	default:
		return fieldOnly
	}
	if _, _, ok := matchedView(turn, true); !ok {
		return true
	}
	var view struct {
		App   string
		Items []fieldEvidence
	}
	if json.Unmarshal([]byte(turn[len(turn)-1].Content), &view) != nil {
		return true
	}
	var field fieldEvidence
	for _, item := range view.Items {
		matches := item.Focused
		if step.Op == "click" {
			matches = item.ID == step.Target
		}
		if matches {
			// Generic web inputs often omit a search subrole. Only a sole,
			// already focused and labeled text field can be proposed in that
			// case. Do not classify it as Searchable or grant auto-browse.
			sole := step.Op != "click" && len(view.Items) == 1 && protocol.BrowserApp(view.App) &&
				item.Role == "AXTextField" && item.Label != "" && item.Label != item.Role
			// A reviewed line can satisfy a field-only request. It cannot
			// authorize a web query, replacement or submission.
			keyboard := item.KeyboardInput && item.ReadOnly && item.ID > 0 && item.Focused && !item.Disabled && !item.VisualOnly && item.Role == "AXTextArea" && step.Op == "type" && fieldOnly && !query
			if field.ID != 0 || !keyboard && !item.eligible(query && !sole) {
				return true
			}
			field = item
		}
	}
	if field.ID == 0 || step.Target != 0 && step.Target != field.ID {
		return true
	}
	if step.Op == "click" {
		return false
	}
	if field.KeyboardInput {
		return step.Op != "type" || query || !field.ReadOnly
	}
	if field.Truncated {
		return true
	}
	switch step.Op {
	case "key":
		return field.Value != c.Search
	case "type":
		return field.Value != ""
	default:
		return query && (field.Value == "" || step.Old != field.Value)
	}
}
