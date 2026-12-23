package integration

import (
	"errors"
	"fmt"
	"slices"

	"orb.local/core/ink"
)

type symbol struct {
	kind, color string
	x, y        int
}

func symbols(s ink.Scene) []symbol {
	var out []symbol
	for _, m := range s.Marks {
		for i, p := range m.Points {
			if p.Glyph != "" && i+1 < len(m.Points) {
				q := m.Points[i+1]
				out = append(out, symbol{p.Glyph, p.Color, p.X + q.X, p.Y + q.Y})
			}
		}
	}
	return out
}

// Do not rely on spoken claims or the daemon's success flag. Compare actual
// scene membership, displacement through intermediate frames and side.
func assess(effect string, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	if slices.Contains(ops, "refused") {
		return errors.New("blocked an unexpected host action")
	}
	if slices.Contains(ops, "safety_pause") {
		return errors.New("unexpected safety pause on inactive host")
	}
	if after.Preview != nil {
		return errors.New("uncommitted preview")
	}
	switch effect {
	case "still", "blocked":
		if len(frames) != 0 || len(ops) != 0 {
			return fmt.Errorf("unexpected dispatch %v or paints %d", ops, len(frames))
		}
		return nil
	}
	if !slices.Contains(ops, "ink_ready") || len(frames) == 0 {
		return fmt.Errorf("no confirmed paint (%v)", ops)
	}
	a, b := symbols(before), symbols(after)
	switch effect {
	case "create":
		if len(after.Marks) != 1 || len(b) != 0 {
			return errors.New("missing blank board")
		}
	case "style":
		if len(before.Marks) != 1 || len(after.Marks) != 1 || slices.Equal(before.Marks[0].Points, after.Marks[0].Points) {
			return errors.New("board style unchanged or redrawn as new layer")
		}
	case "opening", "pair":
		want := 2
		if effect == "opening" {
			want = 32
		}
		if len(b) != want || len(after.Marks) != 2 {
			return fmt.Errorf("want %d separate symbols, got %d in %d layers", want, len(b), len(after.Marks))
		}
	case "move", "white", "black":
		if len(a) == 0 || len(a) != len(b) || len(before.Marks) != len(after.Marks) || len(frames) < 3 {
			return errors.New("missing continuous movement with stable count")
		}
		var moved int
		for _, o := range a {
			if slices.Contains(b, o) {
				continue
			}
			moved++
			var dest []symbol
			for _, p := range b {
				if p.kind == o.kind && p.color == o.color && !slices.Contains(a, p) {
					dest = append(dest, p)
				}
			}
			if len(dest) != 1 {
				return errors.New("missing or ambiguous destination")
			}
			if effect != "move" {
				r := []rune(o.kind)[0]
				if (effect == "white" && (r < '♔' || r > '♙')) || (effect == "black" && (r < '♚' || r > '♟')) {
					return fmt.Errorf("unexpected side moved %s", o.kind)
				}
			}
			mid := false
			for _, frame := range frames {
				f := symbols(frame)
				if len(f) != len(a) {
					return errors.New("unstable animation count")
				}
				for _, other := range a {
					if o != other && !slices.Contains(f, other) {
						return errors.New("unrelated member changed during motion")
					}
				}
				for _, p := range f {
					if p.kind == o.kind && !slices.Contains(a, p) && !slices.Contains(b, p) {
						mid = true
					}
				}
			}
			if !mid {
				return errors.New("no intermediate positions")
			}
		}
		if moved != 1 {
			return fmt.Errorf("expected one move, got %d", moved)
		}
	default:
		return errors.New("unknown check")
	}
	return nil
}
