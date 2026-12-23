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

// Independent typed transfer. No edits on turns 4, 6 and 8. Review all
// replies separately, including 84, the predicted top-edge difference and
// the actual last change. A motionless scene cannot establish an answer.
var overlayTransfer = scenario{"shutters", application.English, false, []turn{
	{"Draw a shutter diagram on my desktop. Start with just one solid blue rectangular panel, wider than tall, with horizontal and vertical edges. No labels or outlines.", "overlay_base"},
	{"Add two filled rectangular shutters over the blue, orange on the left and green on the right, with a gap between them. Match their sizes and align their tops. Keep both inside the panel with room below for at least two shutter heights. They should cover part of the blue. Keep the panel unchanged and add nothing else.", "overlay_pair"},
	{"For this demonstration a step slides one shutter straight down by its own height. Choose either color and take one step now. Keep everything else fixed throughout the demonstration.", "overlay_choose"},
	{"Quick detour, how many hours are in three and a half days? Just answer.", "overlay_still"},
	{"Back to the demonstration. Take another step with the same one.", "overlay_repeat"},
	{"Suppose we reversed just the last step. Which color would have the lower top edge, and by how many shutter heights? Don't do it yet.", "overlay_still"},
	{"Go ahead with that reversal now.", "overlay_reverse"},
	{"What changed in that reversal, and which shutter is lower now? Just explain.", "overlay_still"},
}}

func TestInstalledOverlayTransfer(t *testing.T) { installedTrials(t, []scenario{overlayTransfer}) }

// Split by visible contour, not by stroke or layer count. Reuse the
// independent filled-region observer on each contour without sorting
// away draw order. Only the panel may be partially occluded.
func overlayRects(s ink.Scene) ([]paintRegion, error) {
	var rects []paintRegion
	for _, m := range s.Marks {
		if m.Square != s.Marks[0].Square || len(m.Points) == 0 {
			return nil, errors.New("mismatched projection or empty mark")
		}
		for path := m.Points; len(path) > 0; {
			n := 1
			for n < len(path) && !path[n].Move {
				n++
			}
			m.Points = slices.Clone(path[:n])
			path = path[n:]
			if m.Points[0].Color == "" {
				m.Points[0].Color = m.Color
			}
			regions, err := paintRegions(ink.Scene{Marks: []ink.Stroke{m}}, 1, 1)
			if err != nil {
				return nil, fmt.Errorf("contour %d: %w", len(rects)+1, err)
			}
			rects = append(rects, regions[0])
		}
	}
	return rects, nil
}

type shutterDiagram struct {
	panel, orange, green image.Rectangle
	square               bool
}

func readShutters(s ink.Scene, baseOnly bool) (shutterDiagram, error) {
	rs, err := overlayRects(s)
	if err != nil {
		return shutterDiagram{}, err
	}
	if len(rs) == 0 || rs[0].color != "blue" || rs[0].box.Dx() <= rs[0].box.Dy() {
		return shutterDiagram{}, errors.New("missing wide blue background behind shutters")
	}
	d := shutterDiagram{panel: rs[0].box, square: s.Marks[0].Square}
	if baseOnly && len(rs) == 1 {
		return d, nil
	}
	if baseOnly || len(rs) != 3 {
		return d, fmt.Errorf("unexpected contour count %d", len(rs))
	}
	if rs[1].color == "green" {
		rs[1], rs[2] = rs[2], rs[1]
	}
	d.orange, d.green = rs[1].box, rs[2].box
	if rs[1].color != "orange" || rs[2].color != "green" || d.orange.Size() != d.green.Size() ||
		!d.orange.In(d.panel) || !d.green.In(d.panel) || d.orange.Max.X >= d.green.Min.X {
		return d, fmt.Errorf("wrong shutter paint, size, containment or gap: %v", rs)
	}
	return d, nil
}

func checkOverlayTransfer(effect string, before, after ink.Scene, frames []ink.Scene, ops []string) error {
	if effect == "overlay_still" {
		if !reflect.DeepEqual(before.Marks, after.Marks) {
			return errors.New("changed drawing during a question")
		}
		return assess("still", before, after, frames, ops)
	}
	if len(frames) == 0 || after.Preview != nil || !slices.Contains(ops, "ink_ready") || slices.Contains(ops, "refused") || slices.Contains(ops, "safety_pause") {
		return errors.New("unconfirmed paint or unexpected dispatch")
	}
	got, err := readShutters(after, effect == "overlay_base")
	if err != nil || effect == "overlay_base" {
		return err
	}
	old, err := readShutters(before, effect == "overlay_pair")
	if err != nil {
		return fmt.Errorf("prior scene: %w", err)
	}
	if old.panel != got.panel || old.square != got.square {
		return errors.New("panel changed")
	}
	if effect == "overlay_pair" {
		if got.orange.Min.Y != got.green.Min.Y || got.orange.Max.Y+2*got.orange.Dy() > got.panel.Max.Y {
			return errors.New("uneven tops or insufficient room for two steps")
		}
		return nil
	}
	// Infer the actor from measured relative heights, never from a reply.
	diff := old.orange.Min.Y - old.green.Min.Y
	h := old.orange.Dy()
	for _, orange := range []bool{true, false} {
		lead := diff
		want := old
		mover := &want.orange
		if !orange {
			lead = -lead
			mover = &want.green
		}
		dy := h
		switch effect {
		case "overlay_choose":
			if lead != 0 {
				continue
			}
		case "overlay_repeat":
			if lead != h {
				continue
			}
		case "overlay_reverse":
			if lead != 2*h {
				continue
			}
			dy = -h
		default:
			return fmt.Errorf("unknown shutter effect %q", effect)
		}
		*mover = mover.Add(image.Pt(0, dy))
		if want == got {
			return nil
		}
	}
	return fmt.Errorf("wrong actor or displacement for %s: %v to %v", effect, old, got)
}

func describeOverlayTransfer(r *judgeTurn, s ink.Scene) {
	rects, err := overlayRects(s)
	if err != nil {
		r.Observation = "Unverified shape layout"
		return
	}
	r.Observation = "Filled rectangles in paint order, later paint covers earlier paint. Bounds are (left,top)-(right,bottom), y increases downwards."
	for _, p := range rects {
		r.Observation += fmt.Sprintf(" %s %v.", p.color, p.box)
	}
}

func TestOverlayTransferControls(t *testing.T) {
	rect := func(x, y, w, h int, color string) ink.Stroke {
		return ink.Stroke{Color: color, Points: []ink.Point{{X: x, Y: y, Fill: true}, {X: x + w, Y: y}, {X: x + w, Y: y + h}, {X: x, Y: y + h}, {X: x, Y: y}}}
	}
	base := ink.Scene{Marks: []ink.Stroke{rect(0, 0, 600, 350, "blue")}}
	makePair := func(left, right int) ink.Scene {
		return ink.Scene{Marks: []ink.Stroke{base.Marks[0], rect(350, right, 150, 80, "green"), rect(40, left, 150, 80, "orange")}}
	}
	pair, a, b := makePair(20, 20), makePair(100, 20), makePair(20, 100)
	hidden := makePair(20, 20)
	hidden.Marks[0], hidden.Marks[2] = hidden.Marks[2], hidden.Marks[0]
	for i, c := range []struct {
		effect   string
		from, to ink.Scene
		ok       bool
	}{
		{"overlay_base", ink.Scene{}, base, true},
		{"overlay_pair", base, pair, true},
		{"overlay_pair", base, hidden, false},
		{"overlay_pair", base, makePair(120, 120), false},
		{"overlay_choose", pair, a, true},
		{"overlay_choose", pair, b, true},
		{"overlay_choose", pair, makePair(100, 100), false},
		{"overlay_repeat", a, makePair(180, 20), true},
		{"overlay_repeat", b, makePair(20, 180), true},
		{"overlay_repeat", b, makePair(20, 181), false},
		{"overlay_repeat", b, makePair(100, 100), false},
		{"overlay_reverse", makePair(180, 20), a, true},
		{"overlay_reverse", makePair(20, 180), b, true},
		{"overlay_reverse", makePair(180, 20), pair, false},
		{"overlay_still", a, a, false},
	} {
		err := checkOverlayTransfer(c.effect, c.from, c.to, []ink.Scene{c.to}, []string{"ink_ready"})
		if (err == nil) != c.ok {
			t.Errorf("control %d %s: expected %v, got %v", i, c.effect, c.ok, err)
		}
	}
	check(t, checkOverlayTransfer("overlay_still", a, a, nil, nil))
}
