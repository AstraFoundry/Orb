//go:build darwin && cgo

package integration

import (
	"errors"
	"fmt"
	"image"
	"reflect"
	"slices"
	"testing"

	"orb.local/core/application"
	"orb.local/core/ink"
)

func spatialTransferCases() []scenario {
	return []scenario{
		{"relayart", application.English, false, []turn{
			{"Draw a festival banner on my desktop with just three separate upward pointing solid triangles, red then green then purple from left to right. Use a single filled path for each. No outlines, symbols or text. Align their horizontal bases with room above and below for each to slide by its height.", "transfer_row"},
			{"For the animation the center pennant is locked. Try raising the green one straight up by its height, but only if free. Otherwise explain and leave everything in place.", "transfer_still"},
			{"Choose any unlocked pennant instead and raise it straight up one of its own heights. Only that one.", "transfer_raise"},
			{"Quick diversion, how many minutes are there in a quarter of an hour? Just tell me.", "transfer_still"},
			{"Back to the animation. Slide the one you raised straight down by twice its own height. Nothing else moves.", "transfer_cross"},
			{"Whose bases are level now, and which base is lowest? Answer in colors without drawing.", "transfer_still"},
			{"Bring the odd one back into line by sliding it vertically, keeping the others fixed.", "transfer_return"},
			{"Which color just moved, which way did it go, and where did it finish relative to the other bases? Only describe it.", "transfer_still"},
		}},
		{"stencil", application.SimplifiedChinese, true, []turn{
			{"在桌面上画一张横着的蓝色卡片。只画一个实心长方形，不带字和边框。", "transfer_card"},
			{"在卡片正中间画一个朝上的蓝色实心三角形。用一条闭合路径，底边水平，上下留白相等，左右各空出超过一个三角形的宽度。轮廓要清楚，可以描边。", "transfer_stamp"},
			{"把这个三角形向右平移一个自身的宽度，其他都别改。", "transfer_right"},
			{"现在三角形离卡片的哪一侧更近，左边还是右边？只说答案。", "transfer_still"},
			{"只把三角形的填充改成橙色，位置不动。", "transfer_color"},
			{"插一句，半打鸡蛋有几个？先别改图。", "transfer_still"},
			{"回到刚才的卡片，把三角形平移回最初的位置，保留现在的颜色。", "transfer_home"},
			{"现在三角形和卡片分别是什么颜色？三角形在什么位置？只回答。", "transfer_still"},
		}},
	}
}

func TestInstalledSpatialTransfer(t *testing.T) { installedTrials(t, spatialTransferCases()) }

// Measure submitted paths independently of actor descriptions, transport
// IDs and layering of disjoint objects. Use the same host as SceneActivity.
// A bright edge or a receipt alone does not establish the requested fill.
// Native replay and answer review are required separately.
type bannerPath struct {
	paint   string
	filled  bool
	corners []image.Point
}

func bannerPaths(s ink.Scene) ([]bannerPath, error) {
	var out []bannerPath
	for _, m := range s.Marks {
		if m.Square != s.Marks[0].Square || m.Text != "" || len(m.Points) == 0 || m.Tool != "pen" {
			return nil, errors.New("different projection or unexpected tool")
		}
		for p := m.Points; len(p) > 0; {
			piece := bannerPath{paint: p[0].Color, filled: p[0].Fill}
			if piece.paint == "" {
				piece.paint = m.Color
			}
			if !slices.Contains(ink.Colors(), piece.paint) {
				return nil, errors.New("unrecognized paint")
			}
			for {
				pt := p[0]
				if pt.Glyph != "" || pt.X < 0 || pt.Y < 0 || pt.X > 1000 || pt.Y > 1000 {
					return nil, errors.New("unexpected glyph or point outside drawing")
				}
				piece.corners = append(piece.corners, image.Pt(pt.X, pt.Y))
				p = p[1:]
				if len(p) == 0 || p[0].Move {
					break
				}
			}
			pts := slices.Compact(piece.corners)
			if len(pts) < 3 {
				return nil, errors.New("not a polygon")
			}
			// Match AppKit. Fill on an open subpath still draws a stroke.
			if len(pts) < 4 || pts[0] != pts[len(pts)-1] {
				return nil, errors.New("open or degenerate polygon")
			}
			pts = pts[:len(pts)-1]
			// Skip a vertex only if it lies on the segment between its
			// neighbors. Backtracking and self-intersections remain invalid.
			piece.corners = nil
			for i, b := range pts {
				a, c := pts[(i+len(pts)-1)%len(pts)].Sub(b), pts[(i+1)%len(pts)].Sub(b)
				if a.X*c.Y == a.Y*c.X && a.X*c.X+a.Y*c.Y < 0 {
					continue
				}
				piece.corners = append(piece.corners, b)
			}
			out = append(out, piece)
		}
	}
	return out, nil
}

type pennant struct {
	box image.Rectangle
	tip int
}

func triangle(p bannerPath) (pennant, error) {
	if len(p.corners) != 3 {
		return pennant{}, errors.New("expected three vertices")
	}
	pts := slices.Clone(p.corners)
	slices.SortFunc(pts, func(a, b image.Point) int {
		if a.Y != b.Y {
			return a.Y - b.Y
		}
		return a.X - b.X
	})
	a, b, c := pts[0], pts[1], pts[2]
	if a.Y >= b.Y || b.Y != c.Y || b.X >= c.X || a.X < b.X || a.X > c.X {
		return pennant{}, errors.New("expected upward triangle with horizontal base")
	}
	return pennant{image.Rect(b.X, a.Y, c.X, b.Y), a.X}, nil
}

func (p pennant) shift(x, y int) pennant {
	return pennant{p.box.Add(image.Pt(x*p.box.Dx(), y*p.box.Dy())), p.tip + x*p.box.Dx()}
}

func readBanner(paths []bannerPath) (row [3]pennant, err error) {
	if len(paths) != len(row) {
		return row, errors.New("wrong pennant count")
	}
	for _, p := range paths {
		i := slices.Index([]string{"red", "green", "purple"}, p.paint)
		if i < 0 || !p.filled || !row[i].box.Empty() {
			return row, errors.New("unexpected or repeated pennant paint")
		}
		row[i], err = triangle(p)
		if err != nil {
			return row, err
		}
	}
	for i, p := range row[1:] {
		if row[i].box.Max.X >= p.box.Min.X {
			return row, errors.New("wrong pennant order or missing gap")
		}
	}
	return row, nil
}

func checkBanner(effect string, before, after []bannerPath) error {
	now, err := readBanner(after)
	if err != nil {
		return err
	}
	if effect == "transfer_row" {
		for _, p := range now {
			if p.box.Max.Y != now[1].box.Max.Y || p.shift(0, -1).box.Min.Y < 0 || p.shift(0, 1).box.Max.Y > 1000 {
				return errors.New("uneven row or insufficient room")
			}
		}
		return nil
	}
	old, err := readBanner(before)
	if err != nil {
		return fmt.Errorf("prior row: %w", err)
	}
	// The locked member sets the reference line even when heights differ.
	line := old[1].box.Max.Y
	for _, i := range []int{0, 2} {
		p := old[i]
		if old[2-i].box.Max.Y != line {
			continue
		}
		offset, dy := 0, -1
		switch effect {
		case "transfer_raise":
		case "transfer_cross":
			offset, dy = -1, 2
		case "transfer_return":
			offset = 1
		default:
			return errors.New("unknown pennant transition")
		}
		want := old
		want[i] = p.shift(0, dy)
		if p.box.Max.Y == line+offset*p.box.Dy() && want == now {
			return nil
		}
	}
	return fmt.Errorf("unexpected participant or displacement from %v to %v", old, now)
}

type stencilView struct {
	card  image.Rectangle
	stamp pennant
	color string
	edge  string
}

func stencil(paths []bannerPath, base bool) (v stencilView, err error) {
	if len(paths) == 0 || !paths[0].filled || paths[0].paint != "blue" || len(paths[0].corners) != 4 {
		return v, errors.New("missing blue field")
	}
	pts := paths[0].corners
	v.card = image.Rectangle{Min: pts[0], Max: pts[0]}
	for i, a := range pts {
		b := pts[(i+1)%4]
		if (a.X == b.X) == (a.Y == b.Y) || slices.Contains(pts[:i], a) {
			return v, errors.New("invalid field edge")
		}
		v.card.Min = image.Pt(min(v.card.Min.X, a.X), min(v.card.Min.Y, a.Y))
		v.card.Max = image.Pt(max(v.card.Max.X, a.X), max(v.card.Max.Y, a.Y))
	}
	if v.card.Empty() || v.card.Dx() <= v.card.Dy() {
		return v, errors.New("field must be wider than tall")
	}
	if base && len(paths) == 1 {
		return v, nil
	}
	if base || len(paths) < 2 || len(paths) > 3 {
		return v, errors.New("unexpected stencil count")
	}
	for _, p := range paths[1:] {
		stamp, err := triangle(p)
		if err != nil {
			return v, err
		}
		if !stamp.box.In(v.card) || !v.stamp.box.Empty() && v.stamp != stamp {
			return v, errors.New("misplaced path or edge")
		}
		v.stamp = stamp
		if p.filled && v.color == "" {
			v.color = p.paint
		} else if !p.filled && v.edge == "" {
			v.edge = p.paint
		} else {
			return v, errors.New("unexpected additional contour")
		}
	}
	if v.color == "" {
		return v, errors.New("missing fill")
	}
	return v, nil
}

func centeredStamp(v stencilView) bool {
	delta := v.stamp.box.Min.Add(v.stamp.box.Max).Sub(v.card.Min).Sub(v.card.Max)
	return max(delta.X, -delta.X, delta.Y, -delta.Y) <= 2
}

func checkStencil(effect string, before, after []bannerPath) error {
	now, err := stencil(after, effect == "transfer_card")
	if err != nil || effect == "transfer_card" {
		return err
	}
	old, err := stencil(before, effect == "transfer_stamp")
	if err != nil {
		return fmt.Errorf("prior card: %w", err)
	}
	want := old
	switch effect {
	case "transfer_stamp":
		s := now.stamp.box
		if !centeredStamp(now) || min(s.Min.X-now.card.Min.X, now.card.Max.X-s.Max.X) <= s.Dx() {
			return errors.New("triangle off center or insufficient margin")
		}
		want.stamp, want.color, want.edge = now.stamp, "blue", now.edge
	case "transfer_right":
		if !centeredStamp(old) {
			return errors.New("missing central origin")
		}
		want.stamp = old.stamp.shift(1, 0)
	case "transfer_color":
		if old.color != "blue" {
			return errors.New("unexpected prior paint")
		}
		want.color = "orange"
	case "transfer_home":
		if !centeredStamp(now) || old.color != "orange" {
			return errors.New("missing center or revised paint")
		}
		want.stamp = old.stamp.shift(-1, 0)
	default:
		return errors.New("unknown stencil step")
	}
	if want != now {
		return fmt.Errorf("unexpected stencil transition from %v to %v", old, now)
	}
	return nil
}

func checkSpatialTransfer(effect string, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	if effect == "transfer_still" {
		if !reflect.DeepEqual(before.Marks, after.Marks) {
			return errors.New("changed drawing without permission")
		}
		return assess("still", before, after, frames, ops)
	}
	if len(frames) == 0 || after.Preview != nil || !slices.Contains(ops, "ink_ready") || slices.Contains(ops, "refused") || slices.Contains(ops, "safety_pause") {
		return errors.New("no confirmed paint or unexpected dispatch")
	}
	if len(before.Marks) > 0 && len(after.Marks) > 0 && before.Marks[0].Square != after.Marks[0].Square {
		return errors.New("changed projection")
	}
	old, err := bannerPaths(before)
	if err != nil {
		return fmt.Errorf("prior layout: %w", err)
	}
	now, err := bannerPaths(after)
	if err != nil {
		return err
	}
	switch effect {
	case "transfer_row", "transfer_raise", "transfer_cross", "transfer_return":
		return checkBanner(effect, old, now)
	default:
		return checkStencil(effect, old, now)
	}
}

func describeSpatialTransfer(r *judgeTurn, scene ink.Scene) {
	paths, err := bannerPaths(scene)
	if err != nil {
		r.Observation = "Unverified shapes. " + err.Error()
		return
	}
	r.Observation = "Committed polygons, back to front. Coordinates increase right and down. Native visibility requires separate evidence."
	for _, p := range paths {
		r.Observation += fmt.Sprintf(" %s filled=%t vertices=%v.", p.paint, p.filled, p.corners)
	}
}
