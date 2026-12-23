package computer

import (
	"strings"
	"unicode/utf8"

	"orb.local/core/protocol"
)

// BindKeyboard records an independently observed insertion point. The native
// driver has already checked that it is the single visible caret, with no
// trailing content. AXValue is still read-only. Never select or replace it.
// The line stays local for consent, stale-frame checks and echo comparison.
func (it *Item) BindKeyboard(line string) bool {
	it.KeyboardInput, it.keyboardBound, it.keyboardLine = false, false, ""
	if !it.ReadOnly || it.Role != "AXTextArea" {
		return false
	}
	it.Value, it.Truncated = "", true
	if !it.Focused || it.ID <= 0 || it.W <= 0 || it.H <= 0 || it.VisualOnly || it.RangeEditable || it.InsertOnly ||
		it.SelectedText != "" || !utf8.ValidString(line) || protocol.TextUnits(line) > 1024 || strings.ContainsFunc(line, protocol.UnsafeEditorCharacter) {
		return false
	}
	it.KeyboardInput, it.keyboardBound, it.keyboardLine = true, true, line
	return true
}

func (it Item) keyboardReady(w Window) bool {
	return !w.NoPreview && !w.Dialog && it.KeyboardInput && it.keyboardBound && it.ReadOnly && it.Truncated && it.Focused &&
		it.Role == "AXTextArea" && !it.RangeEditable && !it.InsertOnly && !it.VisualOnly && it.Value == "" && it.SelectedText == ""
}

// As with Skydive's LiveTyping, successful dispatch alone cannot establish
// text delivery. Match the entire new line at the same insertion surface.
func keyboardEcho(before, after Window, p protocol.ComputerStep) bool {
	if p.Op != "type" || p.Target < 0 || p.Target > len(before.Items) || p.Target > 0 && !before.Items[p.Target-1].Focused ||
		!sameSurface(before, after) || before.X != after.X || before.Y != after.Y || before.W != after.W || before.H != after.H {
		return false
	}
	old, now := focusedField(before), focusedField(after)
	return old.keyboardReady(before) && now.keyboardReady(after) && sameFieldBounds(old, now) &&
		old.Label == now.Label && now.keyboardLine == old.keyboardLine+p.Text
}

// A keyboard surface can submit an existing line on Return. Never turn
// an unobserved line or an earlier submission into another execution.
// Check full focus, including controls omitted by a filtered observation.
func needsVerifiedLine(w Window) bool {
	for _, it := range w.Items {
		if it.Focused && it.ReadOnly && it.Role == "AXTextArea" {
			return true
		}
	}
	return false
}
