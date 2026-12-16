package computer

import (
	"crypto/sha256"
	"slices"
	"strings"
	"time"

	"orb.local/core/protocol"
)

// TextSpan identifies an existing, bounded editor. An explicit host
// capability is required. Only the reviewed single-line change is typed.
// The rest of the value stays on the host through dispatch.
func TextSpan(w Window, p protocol.ComputerStep) (Item, bool) {
	selectOnly := p.Op == "select_text" && p.Text == ""
	if !validText(p.Old) || !selectOnly && (p.Op != "replace" || !validText(p.Text)) {
		return Item{}, false
	}
	for _, it := range w.Items {
		if !it.Focused || p.Target != 0 && p.Target != it.ID {
			continue
		}
		if it.Role == "AXTextArea" && it.RangeEditable && !it.Truncated && !it.ReadOnly &&
			(selectOnly || !it.InsertOnly && strings.Contains(it.Value, "\n")) && protocol.ValidEditorDocument(it.Value) && uniqueMatch(it.Value, p.Old) {
			return it, true
		}
	}
	return Item{}, false
}

// Selection is not an edit. Confirm the exact range and unchanged
// field again on the host before presenting the next controls.
func selectionVerified(before, after Window, p protocol.ComputerStep) bool {
	field, ok := TextSpan(before, p)
	if !ok || !sameSurface(before, after) {
		return false
	}
	current := focusedField(after)
	return current.RangeEditable && !current.ReadOnly && !current.Truncated &&
		current.SelectedText == p.Old && current.Value == field.Value && current.Role == field.Role &&
		current.Label == field.Label && current.InsertOnly == field.InsertOnly && sameFieldBounds(field, current)
}

// Count overlapping matches too, such as aa within aaa.
func uniqueMatch(value, old string) bool {
	i := strings.Index(value, old)
	return i >= 0 && i == strings.LastIndex(value, old)
}

// The driver checked that the whole text was visible. A larger value
// also needs a unique focused editor and the live sharing generation.
func sharedDocument(w Window, field Item, lease uint64) bool {
	return lease%2 == 1 && !w.NoPreview && field.Focused && field.Role == "AXTextArea" &&
		field.RangeEditable && !field.InsertOnly && !field.ReadOnly && !field.Truncated &&
		strings.Contains(field.Value, "\n") && protocol.ValidEditorDocument(field.Value) && protocol.TextUnits(field.SelectedText) <= 120
}

func documentView(w Window, items []Item, lease uint64) []Item {
	var out []Item
	for i, it := range items {
		if it.Role != "AXTextArea" || protocol.TextUnits(it.Value) <= 120 || it.Focused && sharedDocument(w, focusedField(w), lease) {
			continue
		}
		if out == nil {
			out = slices.Clone(items)
		}
		it.Value, it.SelectedText, it.SelectionStyle, it.StyleBefore = "", "", "", ""
		it.Truncated, it.RangeEditable, it.LastEditLine = true, false, 0
		out[i] = it
	}
	if out != nil {
		return out
	}
	return items
}

func changeLabel(it Item, p protocol.ComputerStep) string {
	for _, line := range strings.Split(it.Value, "\n") {
		if strings.Contains(line, p.Old) {
			return line + " → " + strings.Replace(line, p.Old, p.Text, 1)
		}
	}
	return p.Old + " → " + p.Text
}

// Only the line number leaves the host. Rebind it to the current
// observation exclusively while the same complete document and editor
// remain visible. A hint never authorizes a replacement.
type editLocation struct {
	partial bool
	mark    editMark
	line    int
	at      time.Time
	lease   uint64
	// Check multi-step Undo without keeping a second copy of the document.
	original   [sha256.Size]byte
	start, end int
}

func rememberEdit(field Item, p protocol.ComputerStep, lease uint64) editLocation {
	prefix, _, _ := strings.Cut(field.Value, p.Old)
	return editLocation{line: 1 + strings.Count(prefix, "\n"), at: time.Now(), lease: lease,
		original: sha256.Sum256([]byte(field.Value)), start: len(prefix), end: len(prefix) + len(p.Text)}
}

func focusedField(w Window) Item {
	var field Item
	for _, it := range w.Items {
		if it.Focused {
			if field.Focused {
				return Item{}
			}
			field = it
			field.ID = 0
		}
	}
	return field
}

func (e editLocation) sameEditor(before, after Window, lease uint64, restored bool) bool {
	if e.line == 0 || e.lease != lease || time.Since(e.at) > time.Minute || !sameSurface(before, after) || before.NoPreview {
		return false
	}
	a, b := focusedField(before), focusedField(after)
	// Some editors select the restored text after Undo. Accept only that
	// exact span after the entire original document has matched. Never
	// relax preflight, partial Undo or subsequent input checks.
	if restored && a.SelectedText == "" && b.SelectedText != "" {
		end := len(b.Value) - (len(a.Value) - e.end)
		if e.start < 0 || end <= e.start || end > len(b.Value) || b.Value[e.start:end] != b.SelectedText {
			return false
		}
		b.SelectedText, b.SelectionStyle = "", ""
	}
	a.Value, b.Value = "", ""
	return a.Focused && a.RangeEditable && a == b
}

func (e editLocation) visible(before, after Window, lease uint64) bool {
	return e.sameEditor(before, after, lease, false) && focusedField(before).Value == focusedField(after).Value
}

// Some editors undo a word or a space at a time. Only report partial
// progress when the exact tail of the approved insertion disappeared.
// Each further Undo still needs a separate request and local approval.
func (e editLocation) undo(before, after Window, lease uint64) (editLocation, string) {
	a, b := focusedField(before).Value, focusedField(after).Value
	restored := sha256.Sum256([]byte(b)) == e.original
	if !e.sameEditor(before, after, lease, restored) {
		return editLocation{}, ""
	}
	if restored {
		return editLocation{}, protocol.EditRestored
	}
	end := e.end - (len(a) - len(b))
	if end >= e.start && end < e.end && e.end <= len(a) && a[:end]+a[e.end:] == b {
		e.end = end
		e.mark = editMark{}
		e.partial = true
		return e, protocol.PartialUndo
	}
	return editLocation{}, ""
}

func (e editLocation) label(items []Item) []Item {
	if e.line > 0 {
		for i, it := range items {
			if it.Focused && it.RangeEditable && it.Role == "AXTextArea" {
				items = slices.Clone(items)
				items[i].LastEditLine = e.line
				break
			}
		}
	}
	return items
}

// A toolbar click can move focus or change unrelated controls. Check
// the actual switch and the current selection before taking another step.
func switchedSelection(before, after Window, button Item) bool {
	if !toggleControl(button) || button.Value != "off" && button.Value != "on" {
		return false
	}
	switched := -1
	for i, it := range after.Items {
		if it.Role == button.Role && it.Label == button.Label && sameFieldBounds(button, it) {
			if it.Value == button.Value || it.Value != "on" && it.Value != "off" {
				return false
			}
			if switched >= 0 {
				return false
			}
			switched = i
		}
	}
	if switched < 0 {
		return false
	}
	// Some toolkits expose focus on both the active editor and the
	// pressed toolbar toggle. Exclude only this verified switch for
	// readback. Keep the full observation for all subsequent preflights.
	if after.Items[switched].Focused {
		after.Items = slices.Clone(after.Items)
		after.Items[switched].Focused = false
	}
	return selectionVerified(before, after, protocol.ComputerStep{Op: "select_text", Old: focusedField(before).SelectedText})
}

// A formatting button may have no checked state. Give feedback only
// for a known change on the same selection in the same complete field.
func selectionStyleChanged(before, after Window) bool {
	a, b := focusedField(before), focusedField(after)
	return a.SelectionStyle != "" && b.SelectionStyle != "" && a.SelectionStyle != b.SelectionStyle &&
		selectionVerified(before, after, protocol.ComputerStep{Op: "select_text", Old: a.SelectedText})
}
