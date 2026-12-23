//go:build darwin && cgo

package integration

import (
	"errors"
	"fmt"
	"image"
	"reflect"
	"slices"
	"strings"

	"orb.local/core/ink"
)

// Like the installed DisplayBoard observer, use the last actual paint.
// Never use a projected plan, a caption, or a tool receipt as geometry.
func checkCollection(effect string, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	if effect == "tray_still" || effect == "swatch_still" {
		if !reflect.DeepEqual(before.Marks, after.Marks) {
			return errors.New("changed scene during a question")
		}
		return assess("still", before, after, frames, ops)
	}
	if len(frames) == 0 || after.Preview != nil || !slices.Contains(ops, "ink_ready") || slices.Contains(ops, "refused") || slices.Contains(ops, "safety_pause") {
		return errors.New("missing final paint or unexpected operation")
	}
	if strings.HasPrefix(effect, "tray_") {
		return checkTray(effect, before, after)
	}
	return checkSwatches(effect, before, after)
}

func traySlots(scene ink.Scene, cols, rows int) ([]paintRegion, error) {
	if len(scene.Marks) == 0 {
		return nil, errors.New("missing tray")
	}
	regions, err := paintRegions(ink.Scene{Marks: scene.Marks[:1]}, cols, rows)
	if err != nil {
		return nil, err
	}
	for _, r := range regions {
		if r.color != "gray" && r.color != "white" {
			return nil, errors.New("wrong base palette")
		}
	}
	return regions, nil
}

type trayItem struct {
	at      cell
	painted paintRegion
}

func readTray(s ink.Scene) (map[string]trayItem, error) {
	slots, err := traySlots(s, 5, 3)
	if err != nil {
		return nil, err
	}
	items := make(map[string]trayItem)
	for _, m := range s.Marks[1:] {
		if m.Text != "" || m.Square != s.Marks[0].Square || len(m.Points) == 0 || len(m.Points)%2 != 0 {
			return nil, errors.New("unexpected overlay")
		}
		for i := 0; i < len(m.Points); i += 2 {
			a, b := m.Points[i], m.Points[i+1]
			if a.Glyph == "" || b.Glyph != "" || b.Move || i > 0 && !a.Move || a.X >= b.X || a.Y >= b.Y {
				return nil, errors.New("invalid symbol bounds")
			}
			if _, exists := items[a.Glyph]; exists {
				return nil, errors.New("duplicate symbol")
			}
			box := image.Rect(a.X, a.Y, b.X, b.Y)
			index := slices.IndexFunc(slots, func(r paintRegion) bool { return box.In(r.box) })
			if index < 0 {
				return nil, errors.New("symbol crosses cell boundary")
			}
			color := a.Color
			if color == "" {
				color = m.Color
			}
			items[a.Glyph] = trayItem{cell{1 + index%5, 3 - index/5}, paintRegion{box, color}}
		}
	}
	return items, nil
}

func checkTray(effect string, before, after ink.Scene) error {
	if effect == "tray_start" || effect == "tray_resize" {
		if len(after.Marks) != 1 {
			return errors.New("expected exactly one blank tray")
		}
		if effect == "tray_start" {
			_, err := traySlots(after, 3, 2)
			return err
		}
		if len(before.Marks) != 1 {
			return errors.New("no tray to replace")
		}
		if _, err := traySlots(before, 3, 2); err != nil {
			return err
		}
		_, err := traySlots(after, 5, 3)
		return err
	}
	if len(before.Marks) == 0 || len(after.Marks) == 0 || !reflect.DeepEqual(before.Marks[0], after.Marks[0]) {
		return errors.New("background changed")
	}
	got, err := readTray(after)
	if err != nil {
		return err
	}
	old, err := readTray(before)
	if err != nil {
		return err
	}
	if len(got) != 4 || effect == "tray_load" && len(old) != 0 || effect != "tray_load" && len(old) != 4 {
		return errors.New("incorrect marker count")
	}
	for glyph, loc := range map[string]cell{"◆": {1, 1}, "●": {2, 1}, "▲": {3, 1}, "✚": {4, 3}} {
		next, prior := got[glyph], old[glyph]
		color := "blue"
		if glyph == "✚" {
			color = "green"
		}
		selected := glyph == "◆" || glyph == "▲"
		if effect != "tray_load" {
			if next.painted.box.Size() != prior.painted.box.Size() {
				return fmt.Errorf("%s resized", glyph)
			}
			if effect == "tray_lift" && selected {
				if prior.painted.color != "red" || prior.at.x != loc.x || next.painted.box.Min.X != prior.painted.box.Min.X {
					return fmt.Errorf("unexpected source or lateral movement for %s", glyph)
				}
				loc.y = prior.at.y + 1
			} else if next.painted.box != prior.painted.box {
				return fmt.Errorf("%s displaced", glyph)
			}
			if selected {
				color = "red"
			}
			if selected && effect == "tray_subset" && prior.painted.color != "blue" || !selected && prior.painted.color != color {
				return fmt.Errorf("wrong starting paint on %s", glyph)
			}
		}
		if next.at != loc || next.painted.color != color {
			return fmt.Errorf("%s at %v in %s, want %v in %s", glyph, next.at, next.painted.color, loc, color)
		}
	}
	return nil
}

// Interpret filled contours independently of path order, orientation,
// common paint or grouping into application strokes.
func swatchRects(s ink.Scene) ([]paintRegion, error) {
	var rects []paintRegion
	for _, m := range s.Marks {
		if m.Text != "" || m.Square != s.Marks[0].Square || len(m.Points) == 0 {
			return nil, errors.New("unexpected annotation")
		}
		for path := m.Points; len(path) > 0; {
			n := 1
			for n < len(path) && !path[n].Move {
				n++
			}
			p := path[:n]
			path = path[n:]
			color := p[0].Color
			if color == "" {
				color = m.Color
			}
			if !p[0].Fill || !slices.Contains(ink.Colors(), color) || p[0].X != p[n-1].X || p[0].Y != p[n-1].Y {
				return nil, errors.New("not a closed fill")
			}
			var box image.Rectangle
			var area int
			for i, a := range p {
				b := p[(i+1)%n]
				if a.Glyph != "" || a.X != b.X && a.Y != b.Y {
					return nil, errors.New("unexpected geometry")
				}
				box = box.Union(image.Rect(a.X, a.Y, a.X+1, a.Y+1))
				area += a.X*b.Y - b.X*a.Y
			}
			box.Max = box.Max.Sub(image.Pt(1, 1))
			if box.Empty() || max(area, -area) != 2*box.Dx()*box.Dy() {
				return nil, errors.New("incomplete rectangle")
			}
			rects = append(rects, paintRegion{box, color})
		}
	}
	if len(rects) != 4 {
		return nil, fmt.Errorf("expected four filled rectangles, got %d", len(rects))
	}
	slices.SortFunc(rects, func(a, b paintRegion) int { return a.box.Min.X - b.box.Min.X })
	for i := 1; i < len(rects); i++ {
		if rects[i-1].box.Max.X >= rects[i].box.Min.X {
			return nil, errors.New("overlapping or touching rectangles")
		}
	}
	return rects, nil
}

func checkSwatches(effect string, before, after ink.Scene) error {
	got, err := swatchRects(after)
	if err != nil {
		return err
	}
	if effect == "swatch_start" {
		top, bottom := 0, 1000
		for i, r := range got {
			top, bottom = max(top, r.box.Min.Y), min(bottom, r.box.Max.Y)
			if i < 3 && r.color != "blue" || i == 3 && r.color != "orange" || top >= bottom {
				return errors.New("incorrect swatch row")
			}
		}
		return nil
	}
	old, err := swatchRects(before)
	if err != nil {
		return err
	}
	if before.Marks[0].Square != after.Marks[0].Square || got[1] != old[1] || got[3] != old[3] {
		return errors.New("unselected swatch or projection changed")
	}
	delta := image.Point{}
	color := got[0].color
	switch effect {
	case "swatch_choose":
		if color == "blue" || color == "orange" || old[0].color != "blue" || old[2].color != "blue" {
			return errors.New("wrong source or no fresh paint")
		}
	case "swatch_lower":
		delta.Y = got[0].box.Min.Y - old[0].box.Min.Y
		if delta.Y <= 0 || color != old[0].color || color != old[2].color {
			return errors.New("missing downward motion or changed color")
		}
	case "swatch_restore":
		if color != "blue" || old[0].color == "blue" || old[2].color == "blue" {
			return errors.New("missing restoration")
		}
	default:
		return errors.New("unknown collection operation")
	}
	for _, i := range []int{0, 2} {
		if got[i].color != color || got[i].box != old[i].box.Add(delta) {
			return fmt.Errorf("wrong geometry or color on swatch %d", i+1)
		}
	}
	return nil
}

// Review only independently observed final geometry, never the desired effect.
func describeCollection(r *judgeTurn, s ink.Scene) {
	if rectangles, err := swatchRects(s); err == nil {
		r.Observation = "Filled rectangles from left to right, x grows right, y grows down."
		for _, v := range rectangles {
			r.Observation += fmt.Sprintf(" %s %v.", v.color, v.box)
		}
		return
	}
	if items, err := readTray(s); err == nil {
		r.Observation = fmt.Sprintf("Observed 5 columns and 3 rows with %d symbols. A1 at lower left.", len(items))
		r.Cells = map[string]string{}
		for glyph, item := range items {
			addr := fmt.Sprintf("%c%d", 'A'+item.at.x-1, item.at.y)
			if _, ok := r.Cells[addr]; ok {
				r.Cells = nil
				r.Observation = "Overlapping markers"
				return
			}
			r.Cells[addr] = glyph + " paint=" + item.painted.color
		}
		return
	}
	if _, err := traySlots(s, 3, 2); err == nil && len(s.Marks) == 1 {
		r.Observation = "Observed 3 columns and 2 rows with no symbols."
		return
	}
	r.Observation = "Unverified layout"
}
