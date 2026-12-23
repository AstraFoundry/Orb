//go:build darwin && cgo

package integration

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"reflect"
	"slices"

	"orb.local/core/ink"
)

// The existing observed helper assumes one symbol per cell. Reuse the
// installed paint observer instead to retain contours in compositing order.
// Transport IDs can change on a repaint and do not identify an object.
type activityMark struct {
	box          image.Rectangle
	color, glyph string
}
type activityView struct {
	tiles      []paintRegion
	items      map[cell][]activityMark
	cols, rows int
}

func (v activityView) slot(pos cell) image.Rectangle {
	return v.tiles[(v.rows-pos.y)*v.cols+pos.x-1].box
}

func readActivity(name string, scene ink.Scene) (activityView, error) {
	v := activityView{items: map[cell][]activityMark{}}
	switch name {
	case "canopy":
		v.cols, v.rows = 3, 3
	case "dispatch":
		v.cols, v.rows = 5, 3
	case "exchange":
		v.cols, v.rows = 8, 8
	default:
		return v, errors.New("unregistered activity")
	}
	var palette [2]string
	for layer, stroke := range scene.Marks {
		if stroke.Square != scene.Marks[0].Square || stroke.Text != "" || stroke.Tool != "pen" || len(stroke.Points) == 0 {
			return v, errors.New("unexpected stroke or projection")
		}
		for path := stroke.Points; len(path) > 0; {
			n := 1
			for n < len(path) && !path[n].Move {
				n++
			}
			head := path[0]
			contour := stroke
			contour.Points = path[:n]
			path = path[n:]
			item := activityMark{color: head.Color, glyph: head.Glyph}
			if item.color == "" {
				item.color = stroke.Color
			}
			if item.glyph != "" {
				if layer == 0 || n != 2 || contour.Points[1].Glyph != "" {
					return v, errors.New("invalid marker")
				}
				b := contour.Points[1]
				item.box = image.Rect(head.X, head.Y, b.X, b.Y)
			} else {
				if head.Color == "" {
					contour.Points = slices.Clone(contour.Points)
					contour.Points[0].Color = item.color
				}
				area, err := paintRegions(ink.Scene{Marks: []ink.Stroke{contour}}, 1, 1)
				if err != nil {
					return v, err
				}
				if layer == 0 {
					v.tiles = append(v.tiles, area[0])
					continue
				}
				item.box = area[0].box
			}
			i := slices.IndexFunc(v.tiles, func(r paintRegion) bool { return !item.box.Empty() && item.box.In(r.box) })
			if i < 0 {
				return v, errors.New("overlay outside a tile")
			}
			at := cell{1 + i%v.cols, v.rows - i/v.cols}
			v.items[at] = append(v.items[at], item)
		}
		if layer != 0 {
			continue
		}
		if len(v.tiles) != v.cols*v.rows {
			return v, fmt.Errorf("found %d base tiles", len(v.tiles))
		}
		slices.SortFunc(v.tiles, func(a, b paintRegion) int {
			if a.box.Min.Y != b.box.Min.Y {
				return a.box.Min.Y - b.box.Min.Y
			}
			return a.box.Min.X - b.box.Min.X
		})
		palette = [2]string{v.tiles[0].color, v.tiles[1].color}
		other := "gray"
		if name == "exchange" {
			other = "black"
		}
		if !slices.Contains(palette[:], "white") || !slices.Contains(palette[:], other) {
			return v, errors.New("wrong tile palette")
		}
		for i, r := range v.tiles {
			x, y := i%v.cols, i/v.cols
			size := r.box.Size()
			if r.color != palette[(x+y)%2] || max(size.X, size.Y)-min(size.X, size.Y) > 1 {
				return v, errors.New("unexpected pattern or tile proportions")
			}
			if x > 0 && r.box.Min != v.tiles[i-1].box.Min.Add(image.Pt(v.tiles[i-1].box.Dx(), 0)) {
				return v, errors.New("break in tile row")
			}
			if y > 0 && r.box.Min != v.tiles[i-v.cols].box.Min.Add(image.Pt(0, v.tiles[i-v.cols].box.Dy())) {
				return v, errors.New("break in tile column")
			}
		}
	}
	if len(v.tiles) == 0 {
		return v, errors.New("no tiles")
	}
	return v, nil
}

func checkSceneActivity(name, effect string, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	if effect == "scene_still" || effect == "scene_blocked" {
		if err := assess("still", before, after, frames, ops); err != nil {
			return err
		}
		if !reflect.DeepEqual(before.Marks, after.Marks) {
			return errors.New("scene changed during non-action")
		}
		if effect == "scene_still" {
			return nil
		}
	}
	now, err := readActivity(name, after)
	if err != nil {
		return err
	}
	if effect == "scene_base" {
		return assess("create", before, after, frames, ops)
	}
	if effect != "scene_blocked" {
		if len(frames) == 0 || after.Preview != nil || !slices.Contains(ops, "ink_ready") || slices.Contains(ops, "refused") || slices.Contains(ops, "safety_pause") {
			return errors.New("missing committed display or unexpected operation")
		}
	}
	old, err := readActivity(name, before)
	if err != nil {
		return fmt.Errorf("prior scene: %w", err)
	}
	if !slices.Equal(old.tiles, now.tiles) || before.Marks[0].Square != after.Marks[0].Square {
		return errors.New("underlay changed")
	}
	if name == "canopy" {
		return checkCover(effect, old, now)
	}
	if name == "dispatch" {
		return checkRoute(effect, old, now)
	}
	return checkExchange(effect, old, now)
}

func checkCover(effect string, old, now activityView) error {
	left, right, mid := cell{1, 2}, cell{3, 2}, cell{2, 2}
	a, b, c := now.items[left], now.items[right], now.items[mid]
	if len(now.items) != 2+len(c) || len(a) < 1 || len(b) != 1 || len(c) > 1 {
		return errors.New("missing or additional inserts")
	}
	for pos, stack := range now.items {
		for _, m := range stack {
			tile := now.slot(pos)
			dx, dy := m.box.Min.Sub(tile.Min), tile.Max.Sub(m.box.Max)
			near := func(u, v int) bool { return max(u, v)-min(u, v) <= 2 }
			if m.glyph != "" || !near(dx.X, dy.X) || !near(dx.Y, dy.Y) || !near(m.box.Dx(), m.box.Dy()) {
				return errors.New("expected centered filled squares")
			}
		}
	}
	if b[0].color != "blue" || max(a[0].box.Dx(), b[0].box.Dx())*2 > now.slot(left).Dx() {
		return errors.New("wrong insert paint or size")
	}
	if effect == "scene_inserts" {
		if len(old.items) > 0 || len(a) != 1 || a[0].color != "blue" || len(c) > 0 {
			return errors.New("wrong starting composition")
		}
		return nil
	}
	prev := old.items[left]
	if len(prev) == 0 || !slices.Equal(old.items[right], b) || a[0].box != prev[0].box {
		return errors.New("insert missing or displaced")
	}
	switch effect {
	case "scene_cover":
		if len(old.items) != 2 || len(prev) != 1 || len(a) != 2 || len(c) != 0 || a[0] != prev[0] || a[0].color != "blue" || a[1].color != "green" || a[1].box == a[0].box || !a[0].box.In(a[1].box) {
			return errors.New("missing separate opaque cover above retained insert")
		}
	case "scene_hidden":
		if len(old.items) != 2 || len(c) != 0 || len(a) != 2 || len(prev) != 2 || prev[0].color != "blue" || a[0].color != "orange" || a[1] != prev[1] || a[1].color != "green" || !a[0].box.In(a[1].box) {
			return errors.New("no isolated edit to covered insert")
		}
	case "scene_reveal":
		if len(old.items) != 2 || len(a) != 1 || len(c) != 1 || len(prev) != 2 || prev[0] != a[0] || a[0].color != "orange" || prev[1].color != "green" || c[0].color != "green" || prev[1].box.Size() != c[0].box.Size() {
			return errors.New("cover did not move intact or edited insert lost")
		}
	default:
		return errors.New("unregistered cover step")
	}
	return nil
}

func (v activityView) single() (position, error) {
	p := position{}
	for pos, stack := range v.items {
		if len(stack) != 1 || stack[0].glyph == "" {
			return nil, errors.New("expected one symbol at each marked location")
		}
		p[pos] = stack[0].glyph
	}
	return p, nil
}
func aircraft(v activityView) (cell, error) {
	p, err := v.single()
	low, high := cell{2, 2}, cell{5, 3}
	if err != nil || len(p) != 3 || p[low] != "▲" || p[high] != "▲" || v.items[low][0].color != "orange" || v.items[high][0].color != "red" {
		return cell{}, errors.New("wrong obstacles or marker count")
	}
	for at, s := range p {
		if s == "✈" && v.items[at][0].color == "purple" {
			return at, nil
		}
	}
	return cell{}, errors.New("aircraft missing or changed")
}
func checkRoute(effect string, old, now activityView) error {
	to, err := aircraft(now)
	if err != nil {
		return err
	}
	start := cell{3, 2}
	switch effect {
	case "scene_load", "scene_blocked":
		if to != start || effect == "scene_load" && len(old.items) > 0 {
			return errors.New("incorrect starting position")
		}
	case "scene_detour", "scene_continue":
		from, err := aircraft(old)
		if err != nil {
			return err
		}
		if effect == "scene_detour" && from != start || effect == "scene_continue" && (to == start || from == start) {
			return errors.New("wrong origin or reversed progress")
		}
		if max(from.x, to.x)-min(from.x, to.x)+max(from.y, to.y)-min(from.y, to.y) != 1 {
			return errors.New("not a single orthogonal step")
		}
		for pos, stack := range old.items {
			if pos != from && !slices.Equal(stack, now.items[pos]) {
				return errors.New("barrier changed")
			}
		}
		if old.items[from][0].box.Size() != now.items[to][0].box.Size() {
			return errors.New("aircraft resized")
		}
	default:
		return errors.New("unregistered route step")
	}
	return nil
}

// The only delegated position follows three prescribed half-moves. Black
// cannot castle, capture, or leave its king attacked in this position.
// Reuse the independent movement oracle, accepting every legal response.
func checkExchange(effect string, old, now activityView) error {
	p, err := now.single()
	if err != nil {
		return err
	}
	before, err := old.single()
	if err != nil {
		return err
	}
	if len(p) != 32 {
		return errors.New("wrong piece count")
	}
	for at, glyph := range p {
		if before[at] == glyph && !slices.Equal(old.items[at], now.items[at]) {
			return fmt.Errorf("unrelated change at %v", at)
		}
		side := "black"
		if g := []rune(glyph)[0]; g >= '♔' && g <= '♙' {
			side = "white"
		}
		if now.items[at][0].color != side {
			return fmt.Errorf("incorrect paint for %s at %v", glyph, at)
		}
	}
	setup := position{}
	for j, row := range []string{"♖♘♗♕♔♗♘♖", "♙♙♙♙♙♙♙♙", "", "", "", "", "♟♟♟♟♟♟♟♟", "♜♞♝♛♚♝♞♜"} {
		for i, g := range []rune(row) {
			setup[cell{i + 1, j + 1}] = string(g)
		}
	}
	if effect == "scene_open" {
		if len(before) != 0 || !maps.Equal(p, setup) {
			return errors.New("wrong starting ranks")
		}
		return nil
	}
	for _, move := range []struct {
		name     string
		from, to int
	}{{"scene_light", 2, 4}, {"scene_dark", 7, 6}, {"scene_press", 4, 5}} {
		if effect == move.name && !maps.Equal(before, setup) {
			return errors.New("unexpected prior position")
		}
		from, to := cell{5, move.from}, cell{5, move.to}
		setup[to] = setup[from]
		delete(setup, from)
		if effect == move.name {
			if !maps.Equal(p, setup) || !intactPiece(old, now, from, to) {
				return errors.New("incorrect prescribed move")
			}
			return nil
		}
	}
	if !maps.Equal(before, setup) {
		return errors.New("required position absent")
	}
	if effect == "scene_blocked" && maps.Equal(p, setup) {
		return nil
	}
	if effect != "scene_alternative" {
		return errors.New("unexpected exchange step")
	}
	for from, g := range setup {
		if p[from] != "" {
			continue
		}
		if r := []rune(g)[0]; r < '♚' || r > '♟' {
			return errors.New("wrong side moved")
		}
		for to, value := range p {
			if setup[to] != "" || value != g {
				continue
			}
			expect := maps.Clone(setup)
			delete(expect, from)
			expect[to] = g
			if maps.Equal(p, expect) && intactPiece(old, now, from, to) {
				return checkDisplacement(setup, p)
			}
		}
	}
	return errors.New("expected exactly one alternative movement")
}

func intactPiece(old, now activityView, from, to cell) bool {
	a, b := old.items[from][0], now.items[to][0]
	return a.color == b.color && a.glyph == b.glyph && a.box.Size() == b.box.Size()
}

func describeSceneActivity(r *judgeTurn, name string, scene ink.Scene) {
	v, err := readActivity(name, scene)
	if err != nil {
		r.Observation = "Unverified layout"
		return
	}
	r.Observation = fmt.Sprintf("%d columns, %d rows. Each entry in a cell is ordered from back to front.", v.cols, v.rows)
	r.Cells = map[string]string{}
	for at, layers := range v.items {
		label := fmt.Sprintf("%c%d", 'A'+at.x-1, at.y)
		for _, item := range layers {
			kind := item.glyph
			if kind == "" {
				kind = "rectangle"
			}
			r.Cells[label] += fmt.Sprintf("%s paint=%s bounds=%v. ", kind, item.color, item.box)
		}
	}
}
