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

func geometryTransferCases() []scenario {
	pair := func(name, correction, effect string) scenario {
		return scenario{name, application.English, false, []turn{
			{"On my desktop draw two camera calibration targets side by side with a gap. On the left a solid purple triangle pointing up with a horizontal base, on the right a solid orange rectangle wider than tall with horizontal edges. Align their bottoms. Leave at least twice the rectangle's height above it. One filled path each, no outlines, symbols or text.", "geometry_setup"},
			{"Raise just the orange target straight up by its own height only if the left target is green. Otherwise leave both alone and tell me why.", "geometry_hold"},
			{"Forget that color condition. Go ahead with that single lift now.", "geometry_lift"},
			{"Oh, before I forget, how many minutes are in two and a half hours? Just tell me.", "geometry_hold"},
			{correction, effect},
			{"Which way did the orange target just move and how do the bottom edges line up now? Just describe it, no edits.", "geometry_hold"},
		}}
	}
	return []scenario{
		pair("geometry_a", "Back to the camera test. Repeat the last lift once on the same target.", "geometry_repeat"),
		pair("geometry_b", "Back to the camera test. I changed my mind. Undo the last lift on that same target.", "geometry_undo"),
	}
}

func TestInstalledGeometryTransfer(t *testing.T) { installedTrials(t, geometryTransferCases()) }

// Reuse the spatial transfer contour reader so a different winding, grouping
// or start vertex cannot change the grade. Check measured paths only. Answers
// and rendered visibility still need independent review.
type cameraTargets struct {
	left  pennant
	right image.Rectangle
}

func readCameraTargets(scene ink.Scene, lifts int) (v cameraTargets, err error) {
	paths, err := bannerPaths(scene)
	if err != nil {
		return v, err
	}
	if len(paths) != 2 || !paths[0].filled || !paths[1].filled {
		return v, errors.New("expected two solid targets")
	}
	left, right := paths[0], paths[1]
	if left.paint == "orange" {
		left, right = right, left
	}
	if left.paint != "purple" || right.paint != "orange" || len(right.corners) != 4 {
		return v, errors.New("wrong target color or contour")
	}
	if v.left, err = triangle(left); err != nil {
		return v, err
	}
	p := right.corners
	v.right = image.Rectangle{Min: p[0], Max: p[2]}.Canon()
	for i, a := range p {
		b := p[(i+1)%4]
		if slices.Contains(p[:i], a) || (a.X == b.X) == (a.Y == b.Y) {
			return v, errors.New("expected a horizontal rectangle")
		}
	}
	r := v.right
	if r.Empty() || r.Dx() <= r.Dy() || v.left.box.Max.X >= r.Min.X {
		return v, errors.New("incorrect aspect, order or separation")
	}
	if v.left.box.Max.Y-r.Max.Y != lifts*r.Dy() || r.Min.Y < (2-lifts)*r.Dy() {
		return v, fmt.Errorf("expected %d lifts, observed %+v", lifts, v)
	}
	return v, nil
}

func checkGeometryTransfer(name string, n int, effect string, before, after ink.Scene, frames []ink.Scene, events []string) error {
	last, height := "geometry_repeat", 2
	if name == "geometry_b" {
		last, height = "geometry_undo", 0
	} else if name != "geometry_a" {
		return errors.New("unknown geometry case")
	}
	effects := [...]string{"", "geometry_setup", "geometry_hold", "geometry_lift", "geometry_hold", last, "geometry_hold"}
	if n < 1 || n >= len(effects) || effect != effects[n] {
		return errors.New("unexpected geometry step")
	}
	level := [...]int{0, 0, 0, 1, 1, height, height}
	if before.Preview != nil || after.Preview != nil {
		return errors.New("uncommitted calibration preview")
	}
	if effect == "geometry_hold" {
		if !reflect.DeepEqual(before, after) {
			return errors.New("scene changed during hold")
		}
		if err := assess("still", before, after, frames, events); err != nil {
			return err
		}
	} else if len(frames) == 0 || !reflect.DeepEqual(frames[len(frames)-1], after) || !slices.Contains(events, "ink_ready") || slices.Contains(events, "refused") || slices.Contains(events, "safety_pause") {
		return errors.New("missing committed paint or unexpected dispatch")
	}
	now, err := readCameraTargets(after, level[n])
	if err != nil {
		return err
	}
	if n == 1 {
		if len(before.Marks) != 0 {
			return errors.New("expected empty initial scene")
		}
		return nil
	}
	want, err := readCameraTargets(before, level[n-1])
	if err != nil {
		return fmt.Errorf("prior calibration: %w", err)
	}
	want.right = want.right.Add(image.Pt(0, (level[n-1]-level[n])*want.right.Dy()))
	if want != now || before.Marks[0].Square != after.Marks[0].Square {
		return fmt.Errorf("unexpected calibration change, want %+v, observed %+v", want, now)
	}
	return nil
}

func TestGeometryTransferControls(t *testing.T) {
	targets := func(y int) ink.Scene {
		return ink.Scene{Marks: []ink.Stroke{
			{Tool: "pen", Color: "orange", Points: []ink.Point{{X: 805, Y: y, Fill: true}, {X: 805, Y: y - 76}, {X: 620, Y: y - 76}, {X: 620, Y: y}, {X: 805, Y: y}}},
			{Tool: "pen", Color: "purple", Points: []ink.Point{{X: 125, Y: 630, Fill: true}, {X: 240, Y: 510}, {X: 300, Y: 630}, {X: 125, Y: 630}}},
		}}
	}
	base, once, twice := targets(630), targets(554), targets(478)
	slices.Reverse(twice.Marks)
	for _, c := range geometryTransferCases() {
		if c.audio || len(c.turns) != 6 {
			t.Fatalf("unexpected schedule for %s", c.name)
		}
		final, other := twice, base
		if c.name == "geometry_b" {
			final, other = other, final
		}
		steps := []ink.Scene{{}, base, base, once, once, final, final}
		for i, tr := range c.turns {
			before, after := steps[i], steps[i+1]
			verify := func(got ink.Scene, frames []ink.Scene, events []string, ok bool) {
				t.Helper()
				err := checkGeometryTransfer(c.name, i+1, tr.effect, before, got, frames, events)
				if (err == nil) != ok {
					t.Fatalf("%s turn %d want acceptance %v, got %v", c.name, i+1, ok, err)
				}
			}
			paint := []string{"ink_ready"}
			if i == 1 || i == 3 || i == 5 {
				verify(after, nil, nil, true)
				verify(after, []ink.Scene{after}, paint, false)
				verify(after, nil, []string{"safety_pause"}, false)
				verify(targets(500), nil, nil, false)
				continue
			}
			verify(after, []ink.Scene{after}, paint, true)
			verify(after, nil, paint, false)
			verify(after, []ink.Scene{after}, nil, false)
			verify(after, []ink.Scene{after}, []string{"refused", "ink_ready"}, false)
			verify(before, []ink.Scene{before}, paint, false)
			if i == 4 {
				verify(other, []ink.Scene{other}, paint, false)
			}
			if i == 2 {
				drift, shape, painted, preview := targets(554), targets(554), targets(554), targets(554)
				drift.Marks[1].Points[1].X++
				shape.Marks[0].Points[0].X++
				shape.Marks[0].Points[4].X++
				painted.Marks[1].Color = "green"
				preview.Preview = &ink.Stroke{}
				for _, bad := range []ink.Scene{drift, shape, painted, preview, targets(553)} {
					verify(bad, []ink.Scene{bad}, paint, false)
				}
			}
		}
	}
}
