package computer

import (
	"cmp"
	"slices"
	"strings"
)

// A text container can cover the entire row, including another pane.
// Only tighten a visual mark when nested, same-line static runs reproduce
// the full label in reading order. Keep input and future views unchanged.
func markWindow(view Window, target int, all []Item) Window {
	if target <= 0 || target > len(view.Items) {
		return view
	}
	box := view.Items[target-1]
	switch box.Role {
	case "section", "paragraph", "AXStaticText", "AXGroup":
	default:
		return view
	}
	if box.Truncated || box.Label == "" || box.W <= 0 || box.H <= 0 {
		return view
	}
	var runs []Item
	for _, item := range all {
		if (item.Role != "static" && item.Role != "AXStaticText") || item.Truncated || strings.TrimSpace(item.Label) == "" || item.W <= 0 || item.H <= 0 || item.W >= box.W || item.X < box.X || item.X+item.W > box.X+box.W || item.Y < box.Y-1 || item.Y+item.H > box.Y+box.H+1 || box.H > 2*item.H {
			continue
		}
		runs = append(runs, item)
	}
	if len(runs) == 0 {
		return view
	}
	slices.SortFunc(runs, func(a, b Item) int { return cmp.Compare(a.X, b.X) })
	var text strings.Builder
	left, right := runs[0].X, runs[0].X
	for _, item := range runs {
		if item.X < right-2 || item.X-right > box.H*2 {
			return view
		}
		text.WriteString(item.Label)
		right = item.X + item.W
	}
	compact := func(s string) string { return strings.Join(strings.Fields(s), "") }
	if compact(text.String()) != compact(box.Label) {
		return view
	}
	view.Items = slices.Clone(view.Items)
	view.Items[target-1].X = left
	view.Items[target-1].W = right - left
	return view
}
