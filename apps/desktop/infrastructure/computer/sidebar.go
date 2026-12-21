package computer

import (
	"context"
	"strings"
	"time"
)

// Search is forgiving about the nonbreaking hyphens used by macOS. The
// returned labels, frame checks and approval still use the original string.
var searchSeparators = strings.NewReplacer("-", "", "‑", "", "‐", "")

func searchLabel(label string) string {
	return searchSeparators.Replace(strings.ToLower(label))
}

// Menu commands have no screen coordinates. Only an exact native press
// in the reviewed Settings window can open one.
func (it Item) paneMenu() bool {
	return it.NativeSelect && it.Role == "AXMenuItem" && !it.Selected && !it.Sidebar &&
		!it.VisualOnly && it.Label != "" && it.X == 0 && it.Y == 0 && it.W == 0 && it.H == 0
}

func (it Item) paneTarget() bool {
	return it.Sidebar && it.Role == "AXRow" || it.paneMenu()
}

// Settings can update a battery chart or network scan during review. Only
// native pane navigation may ignore those unrelated changes. Require an
// identical sidebar, selection, focus and window, including item IDs.
func sameSidebar(a, b Window) bool {
	if !sameSurface(a, b) || a.App != "com.apple.systempreferences" || a.Dialog || a.NoPreview || a.X != b.X || a.Y != b.Y || a.W != b.W || a.H != b.H || a.Edited != nil || b.Edited != nil {
		return false
	}
	pinned := func(it Item) bool { return it.Sidebar || it.paneMenu() || it.Focused || it.Selected }
	j := 0
	for _, it := range a.Items {
		if !pinned(it) {
			continue
		}
		for j < len(b.Items) && !pinned(b.Items[j]) {
			j++
		}
		if j == len(b.Items) || it != b.Items[j] {
			return false
		}
		j++
	}
	for ; j < len(b.Items); j++ {
		if pinned(b.Items[j]) {
			return false
		}
	}
	return true
}

func paneSelected(w Window, target Item) bool {
	if w.Dialog || w.NoPreview || !target.paneTarget() || target.Label == "" ||
		!strings.EqualFold(w.Title, target.Label) {
		return false
	}
	found := false
	for _, it := range w.Items {
		if !it.Sidebar {
			continue
		}
		if it.Selected && it.Label != target.Label {
			return false
		}
		if it.Label == target.Label {
			if found || !it.Selected || it.Role != "AXRow" || !target.paneMenu() &&
				(it.X != target.X || it.Y != target.Y || it.W != target.W || it.H != target.H) {
				return false
			}
			found = true
		}
	}
	return found
}

// Orca's RowSelectionClick verifies the selection after dispatch. Settings
// publishes AXSelected before replacing the detail pane, so wait for its
// title too. Never send a second input to settle a pending transition.
func (s *Session) readPane(ctx context.Context, before Window, target Item) (Window, bool) {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return Window{}, false
		case <-time.After(85 * time.Millisecond):
		}
		if s.InputChanged() {
			return Window{}, false
		}
		w, err := s.Driver.Read(ctx)
		if err != nil {
			continue
		}
		if w.App != before.App || w.ID != before.ID || w.Dialog || w.NoPreview || s.InputChanged() {
			return Window{}, false
		}
		if paneSelected(w, target) {
			return w, true
		}
	}
	return Window{}, false
}

func changedReason(a, b Window) string {
	switch {
	case a.App != b.App || a.ID != b.ID || a.Dialog != b.Dialog:
		return "window"
	case a.NoPreview != b.NoPreview:
		return "protection"
	case a.Title != b.Title:
		return "title"
	case a.X != b.X || a.Y != b.Y || a.W != b.W || a.H != b.H:
		return "geometry"
	default:
		for i, it := range a.Items {
			if i < len(b.Items) && it.Role == "AXScrollArea" && b.Items[i].Role == it.Role &&
				it.ScrollY != "" && b.Items[i].ScrollY != "" && it.ScrollY != b.Items[i].ScrollY {
				return "scroll_position"
			}
		}
		return "controls"
	}
}
