package computer

import "orb.local/core/protocol"

// ScrollDistance uses a single wheel event even for a longer gesture.
// The optional multiplier is restricted to four overlapping increments.
func ScrollDistance(w Window, p protocol.ComputerStep) int {
	if p.Pages < 0 || p.Pages > 4 {
		return 0
	}
	return ScrollDelta(w, p.Target, p.Op) * max(1, p.Pages)
}

// ScrollDelta returns one reviewed wheel movement in AUV logical pixels.
// Keep part of a short pane in view so the next observation overlaps.
// A row may be the target. Use the smallest visible scroll area under
// its centre, never the row height or an unrelated pane.
func ScrollDelta(w Window, target int, op string) int {
	if target < 1 || target > len(w.Items) || (op != "scroll_down" && op != "scroll_up") {
		return 0
	}
	it := w.Items[target-1]
	x, y := it.X+it.W/2, it.Y+it.H/2
	height := 640
	if w.H > 0 {
		height = min(height, w.H)
	}
	for _, a := range w.Items {
		switch a.Role {
		case "AXScrollArea", "scroll pane":
		case "AXTextArea":
			if !a.Truncated {
				continue
			}
		default:
			continue
		}
		if a.H > 0 && x >= a.X && x < a.X+a.W && y >= a.Y && y < a.Y+a.H {
			height = min(height, a.H)
		}
	}
	delta := max(1, height*3/4)
	if op == "scroll_up" {
		return -delta
	}
	return delta
}
