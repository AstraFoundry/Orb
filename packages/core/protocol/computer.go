package protocol

import (
	"orb.local/core/ink"
	"strings"
)

const (
	CapabilityInputGate = "host.input-gate"
	ActionReady         = "action.ready"
	ActionCommit        = "action.commit"
	ActionRecheck       = "action.recheck"
	ActionComputerFrame = "computer.frame"
	ActionDiscardInk    = "computer.discard-ink"
	ActionWindowPreview = "computer.preview"
	ActionComputer      = "computer.step"
	ActionCancel        = "action.cancel"

	// Host-only operations. A display token cannot address window input.
	PauseComputer   = "pause_control"
	DisplayBegin    = "display_begin"
	DisplayInk      = "display_ink"
	DisplayClear    = "display_clear"
	DisplayCircle   = "display_circle"
	DisplayWindow   = "display_window"
	DisplaySnapshot = "display_snapshot"
	DisplayRegion   = "display_region"
)

// WindowPreview is an internal read against an already issued frame.
// The host still owns the sharing lease and the choice of window.
type WindowPreview struct {
	Frame string `json:"frame"`
}

// DisplayRegionBox is passive ink geometry in thousandths of a single
// captured display, measured from the top left. It cannot target input.
type DisplayRegionBox struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

// ComputerStep addresses host-issued controls or a visible caption for ink only.
// Only an isolated ink packet may supply normalized drawing points.
type ComputerStep struct {
	VerifyInk       bool              `json:"verify_ink,omitempty"`        // Private request for the applied display projection.
	ReviewScope     string            `json:"review_scope,omitempty"`      // Daemon-issued user turn. Never a model-supplied permission.
	UserTextMatched bool              `json:"user_text_matched,omitempty"` // Text supplied in this turn, checked again against native field evidence.
	ExpectedSurface uint32            `json:"expected_surface,omitempty"`  // Host-only window constraint for a fresh observation.
	ExpectedApp     string            `json:"expected_app,omitempty"`      // Daemon-only binding for observations after launch or skipped input.
	PriorInk        string            `json:"prior_ink,omitempty"`         // host-only display revision target
	TranslateInk    bool              `json:"translate_ink,omitempty"`     // host-only motion of identified members
	RetireInk       string            `json:"retire_ink,omitempty"`        // host-only layer to remove on commit
	Region          *DisplayRegionBox `json:"region,omitempty"`
	Ink             *ink.Update       `json:"ink,omitempty"`
	// Restrict a follow-up proposal to an unfinished, verified Undo.
	ContinueUndo bool   `json:"continue_undo,omitempty"`
	Reset        bool   `json:"reset,omitempty"`
	Query        string `json:"query,omitempty"`
	Op           string `json:"op"`
	Frame        string `json:"frame,omitempty"`
	Target       int    `json:"target,omitempty"`
	Pages        int    `json:"pages,omitempty"`
	To           int    `json:"to,omitempty"`
	Old          string `json:"old,omitempty"`
	Text         string `json:"text,omitempty"`
	VisibleText  string `json:"visible_text,omitempty"`
	Color        string `json:"color,omitempty"`
	Background   string `json:"background,omitempty"`
	Key          string `json:"key,omitempty"`
}

func (p ComputerStep) InkOnly() bool {
	return p.Ink != nil && p == (ComputerStep{Op: "ink", Frame: p.Frame, Ink: p.Ink})
}

// CaptionMark excludes every input and every reference to a control.
// The host must still locate the caption on the current shared picture.
func (p ComputerStep) CaptionMark() bool {
	return p.Region == nil && (p.Op == "highlight" || p.Op == "arrow" || p.Op == "circle") &&
		p.VisibleText != "" && p.Target == 0 && p.To == 0 && p.Text == "" && p.Key == "" &&
		p.Old == "" && p.Query == "" && p.Pages == 0 && !p.ContinueUndo
}

// InputDelivered identifies an input followed by an updated accessibility
// observation from the original window. It carries no success guarantee.
const InputDelivered = "input_delivered: verify effect from items before continuing"

// The Settings row and window title agree. This proves navigation only.
const PaneOpened = "input_delivered: the selected sidebar row and settings pane match. Only the pane is confirmed. Check its current controls before describing any setting. Do not toggle an already enabled switch."

// Only a UI observation. A cleared edit indicator cannot attest to disk state.
const ChangeMarkCleared = "input_delivered: the editor cleared its change indicator after Save. File contents on disk unverified."

// These transitions only report a change of focus. Neither verifies a
// choice or a file write.
const (
	DialogOpened = "input_delivered: a dialog opened. Check the current choices. No final result is confirmed."
	DialogClosed = "input_delivered: dialog closed. Check the current window and finish any remaining edits. Never repeat Save or reopen a dialog to check."
)

// The same named binary control changed state in the original window.
// These receipts cover the visible control only, never an external effect.
const (
	SwitchOn  = "input_delivered: switch changed from off to on"
	SwitchOff = "input_delivered: switch changed from on to off"
)

// SaveControl identifies an ordinary save command by the observed
// control, never by the proposed action label. It cannot prove a write.
func SaveControl(role, label string) bool {
	switch role {
	case "button", "AXButton", "menu item", "AXMenuItem":
		return strings.EqualFold(label, "Save") || label == "保存"
	}
	return false
}

func SwitchRole(role string) bool {
	switch role {
	case "toggle button", "check box", "radio button", "AXCheckBox", "AXRadioButton", "AXToggleButton", "AXSwitch":
		return true
	}
	return false
}

// SelectionSwitched is evidence of a state change on a selected range.
// It carries no proof of persistence or of a larger requested outcome.
const SelectionSwitched = "input_delivered: the switch changed and the same text remains selected. This does not prove a save."

// EditRestored follows an Undo with a matching complete editor value.
const EditRestored = "input_delivered: original editor text fully restored. Stop undoing. If done, say only that the original text is back. No disk state is verified."

const PartialUndo = "input_delivered: only part of the last replacement was undone. Original text not yet restored. If asked to undo that edit, request another reviewed key undo."

// NavigationKey identifies directional keys for observation timing. The
// host still validates and reviews the actual chord before dispatch.
func NavigationKey(key string) bool {
	switch key {
	case "left", "right", "up", "down", "control_left", "control_right", "page_up", "page_down", "home", "end", "document_start", "document_end":
		return true
	}
	return false
}

// GridRole identifies a collection, never a particular child or point.
func GridRole(role string) bool {
	switch role {
	case "calendar", "table", "tree table", "AXTable", "AXGrid", "AXOutline":
		return true
	}
	return false
}

// BrowserApp restricts browser shortcuts to known foreground bundle IDs.
func BrowserApp(app string) bool {
	switch app {
	case "com.apple.Safari", "com.google.Chrome", "com.microsoft.edgemac", "org.mozilla.firefox", "com.brave.Browser", "company.thebrowser.Browser":
		return true
	}
	return false
}
