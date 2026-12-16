package computer

import (
	"cmp"
	"slices"

	"orb.local/core/protocol"
)

// Preserve the first controls and any existing focus/selection. Reserve
// part of a full view for labels under a focused field and icon buttons
// which cannot be found by searching their visible text. Never renumber
// the full tree used to check focus, review and physical input.
func visibleItems(items []Item) []Item {
	const limit = 64
	if len(items) <= limit {
		return items
	}
	var field, cell Item
	for _, it := range items {
		if it.Focused && (it.Role == "table cell" || it.Role == "AXCell") {
			cell = it
		}
		if it.Focused && (it.Role == "AXTextField" || it.Role == "AXTextArea" || it.Role == "AXComboBox") {
			field = it
			break
		}
	}
	// A focused cell has its own toolbar even when its contents are
	// not exposed as selected text. Rank by geometry, never by label.
	anchor := field
	if field.SelectedText == "" {
		anchor = cell
	}
	var focused, selected, nearby, menus, icons, toggles []Item
	for _, it := range items[limit:] {
		gap := it.Y - (field.Y + field.H)
		switch {
		case it.Focused:
			focused = append(focused, it)
		case it.Selected:
			selected = append(selected, it)
		case anchor.Focused && toggleControl(it):
			toggles = append(toggles, it)
		case it.Role == "AXPopUpButton" || it.Role == "AXComboBox" || it.Role == "combo box":
			menus = append(menus, it)
		case it.VisualOnly && len(icons) < 12:
			icons = append(icons, it)
		case field.W > 0 && gap >= 0 && gap < max(field.H*10, 140) && it.X < field.X+field.W && it.X+it.W > field.X:
			switch it.Role {
			case "AXStaticText", "label", "static", "AXRow", "AXListItem", "list item", "table cell":
				nearby = append(nearby, it)
			}
		}
	}
	slices.SortStableFunc(nearby, func(a, b Item) int { return cmp.Compare(a.Y, b.Y) })
	// A selection frequently enables a separate toolbar.
	// Prefer switches in the closest row above the selected text.
	slices.SortStableFunc(toggles, func(a, b Item) int {
		if (a.Y > anchor.Y) != (b.Y > anchor.Y) {
			if a.Y > anchor.Y {
				return 1
			}
			return -1
		}
		if a.Y > anchor.Y {
			return cmp.Compare(a.Y, b.Y)
		}
		return cmp.Compare(b.Y, a.Y)
	})
	extra := append(focused, selected...)
	extra = append(extra, toggles[:min(16, len(toggles))]...)
	extra = append(extra, nearby[:min(8, len(nearby))]...)
	extra = append(extra, menus[:min(6, len(menus))]...)
	extra = append(extra, icons...)
	if len(extra) == 0 {
		return items[:limit]
	}
	visible := slices.Clone(items[:limit])
	// In a crowded panel keep focus and the closest rows first.
	for i := limit - 1; i >= 0 && len(extra) > 0; i-- {
		old := visible[i]
		if old.Focused || old.Selected || old.VisualOnly || anchor.Focused && toggleControl(old) {
			continue
		}
		next := extra[0]
		extra = extra[1:]
		next.ID = i + 1
		visible[i] = next
	}
	return visible
}

func toggleControl(it Item) bool {
	return protocol.SwitchRole(it.Role)
}

// Add readback hints to the outgoing view only. The original labels,
// field values and identity checks still drive approval and dispatch.
func fieldHints(items []Item, styleBefore string) []Item {
	var out []Item
	for i, field := range items {
		if field.ReadOnly || field.Truncated || field.VisualOnly && field.Role != "AXPopUpButton" {
			continue
		}
		switch field.Role {
		case "button", "AXButton":
			field.LeftLabel = buttonRowLabel(items, field)
		case "AXTextField", "AXComboBox", "AXSpinButton", "AXPopUpButton":
			field.LeftLabel = adjacentLabel(items, field)
		case "AXTextArea":
			// Some accessibility bridges report a single-row edit as
			// a text area. Keep the same geometry and ambiguity checks.
			field.LeftLabel = adjacentLabel(items, field)
			if field.Focused && field.SelectedText != "" && field.SelectionStyle != "" {
				field.StyleBefore = styleBefore
			}
		default:
			continue
		}
		field.Empty = field.Value == "" && (field.Role == "AXTextField" || field.Role == "AXTextArea" || field.Role == "AXComboBox")
		if field != items[i] {
			if out == nil {
				out = slices.Clone(items)
			}
			out[i] = field
		}
	}
	if out != nil {
		return out
	}
	return items
}

// Only one short, already visible caption in the same row may qualify.
func adjacentLabel(items []Item, field Item) string {
	if field.W <= 0 || field.H <= 0 {
		return ""
	}
	found := ""
	dropdown := field.Role == "AXPopUpButton"
	limit := min(24, field.H)
	if dropdown {
		limit = min(48, field.H)
	}
	for _, label := range items {
		if (label.Role != "AXStaticText" && label.Role != "label" && label.Role != "static" && !(dropdown && toggleControl(label))) ||
			label.Label == "" || label.W <= 0 || label.H <= 0 || label.H > field.H*2 ||
			label.Truncated || label.VisualOnly || label.ID <= 0 ||
			field.Role == "AXTextArea" && field.H > 3*label.H {
			continue
		}
		gap := field.X - (label.X + label.W)
		center := label.Y + label.H/2
		if gap < 0 || gap > limit || center < field.Y || center >= field.Y+field.H {
			continue
		}
		if found != "" || len(label.Label) > 72 {
			return ""
		}
		found = label.Label
	}
	if found == field.Label {
		return ""
	}
	return found
}

// Repeated form buttons can be far from their captions. Require a
// second row in the same column and an unobstructed gap in this row.
// This context is for the model and operator only, never for dispatch.
func buttonRowLabel(items []Item, button Item) string {
	if button.VisualOnly || button.Truncated || button.H <= 0 || button.W <= 0 || !validText(button.Label) {
		return ""
	}
	column := false
	nearest := Item{}
	for _, it := range items {
		if it.ID == button.ID || it.W <= 0 || it.H <= 0 {
			continue
		}
		if it.Role == button.Role && it.X == button.X && it.W == button.W && it.H == button.H && (it.Y+it.H <= button.Y || it.Y >= button.Y+button.H) {
			column = true
		}
		center := it.Y + it.H/2
		gap := button.X - (it.X + it.W)
		if center < button.Y || center >= button.Y+button.H || gap < 0 || gap > min(240, button.H*7) {
			continue
		}
		if nearest.ID != 0 || it.ID <= 0 {
			return ""
		}
		nearest = it
	}
	if !column || nearest.VisualOnly || nearest.Truncated || nearest.H > button.H*2 || !validText(nearest.Label) || len(nearest.Label) > 72 || nearest.Label == button.Label {
		return ""
	}
	switch nearest.Role {
	case "AXStaticText", "static", "label":
		return nearest.Label
	}
	return ""
}
