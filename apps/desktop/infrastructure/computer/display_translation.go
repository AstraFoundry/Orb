package computer

import (
	"math"
	"slices"
	"time"

	"orb.local/core/ink"
)

// As in Skydive's separate InkMotion and InkPlayback, the renderer owns
// timing. Cascade binds member identity before projection. The host keeps
// a single layer in its existing slot throughout the transition.
type layerTransition struct {
	slot     int // one-based moving layer, zero for atomic revisions
	duration time.Duration
	target   []ink.Point
	retire   bool
}

// A projected fill may carry an extra pass tracing the exact same path
// for contrast on its current tile. Keep the original passes in flight,
// then switch to the destination's contrast at the final paint. This also
// handles a compound outline traced after all its filled subpaths.
func motionContours(points []ink.Point, foldEdges bool) (paths [][]ink.Point, order []int) {
	for len(points) > 0 {
		end := 1
		for end < len(points) && !points[end].Move {
			end++
		}
		path := points[:end]
		points = points[end:]
		index := len(paths)
		if foldEdges && !path[0].Fill && path[0].Glyph == "" {
			for i := len(paths) - 1; i >= 0 && paths[i][0].Fill; i-- {
				if slices.EqualFunc(paths[i], path, func(a, b ink.Point) bool { return a.X == b.X && a.Y == b.Y }) {
					index = i
					break
				}
			}
		}
		order = append(order, index)
		if index == len(paths) {
			paths = append(paths, path)
		}
	}
	return paths, order
}

func motionTarget(from, to ink.Stroke, foldEdges bool) []ink.Point {
	before, order := motionContours(from.Points, foldEdges)
	after, _ := motionContours(to.Points, foldEdges)
	if len(before) != len(after) {
		return nil
	}
	for i, path := range before {
		a, b := path[0], after[i][0]
		if a.Color == "" {
			a.Color = from.Color
		}
		if b.Color == "" {
			b.Color = to.Color
		}
		if len(path) != len(after[i]) || a.Color != b.Color || a.Fill != b.Fill || a.Glyph != b.Glyph {
			return nil
		}
	}
	if !foldEdges {
		return to.Points
	}
	target := make([]ink.Point, 0, len(from.Points))
	for _, i := range order {
		target = append(target, after[i]...)
	}
	return target
}

// Preserve path topology and effective painting attributes. Projected grid
// cells can differ slightly in size, so interpolate corresponding points.
// Rigid shapes retain a common displacement, including their closing point.
func (m *layerTransition) plan(d Display, from, to ink.Stroke) bool {
	if from.Tool != to.Tool || from.Text != to.Text || from.Width != to.Width || from.Square != to.Square {
		return false
	}
	// Prefer exact correspondence, including intentional coincident strokes.
	m.target = motionTarget(from, to, false)
	if m.target == nil {
		m.target = motionTarget(from, to, true)
		if m.target == nil {
			return false
		}
	}
	if from.Square {
		d.W, d.H = min(d.W, d.H), min(d.W, d.H)
	}
	var distance float64
	for i, a := range from.Points {
		b := m.target[i]
		distance = max(distance, math.Hypot(float64(b.X-a.X)*float64(d.W), float64(b.Y-a.Y)*float64(d.H))/1000)
	}
	if distance == 0 {
		return false
	}
	// Bound short cell hops and full-screen crossings to keep both legible.
	m.duration = min(480*time.Millisecond, max(180*time.Millisecond, time.Duration(distance/1500*float64(time.Second))))
	return true
}

func (m layerTransition) at(prior, next ink.Scene, elapsed time.Duration) ink.Scene {
	i := m.slot - 1
	out := ink.Scene{Marks: slices.Clone(next.Marks)}
	out.Marks[i] = prior.Marks[i]
	points := slices.Clone(prior.Marks[i].Points)
	out.Marks[i].Points = points
	t := float64(elapsed) / float64(m.duration)
	t = t * t * (3 - 2*t)
	for j, p := range points {
		target := m.target[j]
		points[j].X += int(math.Round(float64(target.X-p.X) * t))
		points[j].Y += int(math.Round(float64(target.Y-p.Y) * t))
	}
	return out
}
