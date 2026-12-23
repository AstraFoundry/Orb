package computer

import (
	"context"
	"math"
	"slices"
	"time"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
)

// Like Skydive's previewedInkPoints and InkMotion, separate the part already
// shown from the distance left to play. Orb uses linear segments so every
// intermediate pen tip lies on the final path, including at sharp corners.
type strokeMotion struct {
	stroke   ink.Stroke
	distance []float64
	duration time.Duration
}

func newMotion(d Display, stroke ink.Stroke, shown int, final bool) strokeMotion {
	points := stroke.Points
	if stroke.Tool == "text" || len(points) <= max(shown, 1) {
		return strokeMotion{}
	}
	if stroke.Square {
		d.W, d.H = min(d.W, d.H), min(d.W, d.H)
	}
	lengths := make([]float64, len(points))
	var distance float64
	// AppKit strokes an open fill until its path closes. An animated
	// prefix would extend by half a pen width beyond the final silhouette.
	// Give a filled contour zero travel so a frame can only include it
	// whole. Preserve pen travel on both sides of it.
	fill := points[0].Fill
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		if b.Move {
			fill = b.Fill
		} else if i >= shown && !fill {
			distance += math.Hypot(float64(b.X-a.X)*float64(d.W), float64(b.Y-a.Y)*float64(d.H)) / 1000
		}
		lengths[i] = distance
	}
	// A small buffer smooths bursts. Bound the time added to a streamed
	// update, and allow longer playback when given a whole drawing at once.
	budget := 65 * time.Millisecond
	if final {
		budget = 350 * time.Millisecond
		if shown == 0 {
			budget = 950 * time.Millisecond
		}
	}
	const speed = 2200 // logical points per second
	return strokeMotion{stroke, lengths, min(budget, time.Duration(distance/speed*float64(time.Second)))}
}

func (m strokeMotion) at(elapsed time.Duration) ink.Stroke {
	out := m.stroke
	if elapsed >= m.duration {
		return out
	}
	distance := m.distance[len(m.distance)-1] * float64(elapsed) / float64(m.duration)
	i, exact := slices.BinarySearch(m.distance, distance)
	if i == 0 && out.Points[0].Fill {
		for i+1 < len(out.Points) && !out.Points[i+1].Move {
			i++
		}
		exact = true
	}
	// Symbol coordinates are a bounding box, not endpoints of a pen
	// segment. Reveal the complete symbol at its original scale.
	if m.stroke.Points[i].Glyph != "" {
		i++
		exact = true
	} else if i > 0 && m.stroke.Points[i-1].Glyph != "" {
		exact = true
	}
	if exact || i == 0 {
		out.Points = out.Points[: i+1 : i+1]
		return out
	}
	a, b := out.Points[i-1], out.Points[i]
	f := (distance - m.distance[i-1]) / (m.distance[i] - m.distance[i-1])
	tip := ink.Point{X: a.X + int(math.Round(f*float64(b.X-a.X))), Y: a.Y + int(math.Round(f*float64(b.Y-a.Y)))}
	out.Points = append(out.Points[:i:i], tip)
	return out
}

// A preview of a replacement is staged. Even a single filled shape or
// line would lose its old pixels while only the new prefix was visible.
func (b *DisplayBoard) previewVisible() bool {
	return b.scene.Preview != nil && b.revision == 0
}

// Called on the host action worker. Each AppKit draw is synchronous and the
// main thread never waits for a frame. Only the exact final scene is saved.
// A slow compositor skips intermediate positions instead of building a queue.
func (b *DisplayBoard) paintScene(ctx context.Context, next ink.Scene, status string, transition layerTransition, clock *stepClock) error {
	// Only new layers play incrementally. A staged revision has already
	// passed the same prefix, lease, cancellation and dispatch checks.
	var motion strokeMotion
	var shown int
	if prev := b.scene.Preview; prev != nil {
		shown = len(prev.Points)
	}
	switch status {
	case "ink_begin", "ink_delta", "ink_resume":
		motion = newMotion(b.screen, *next.Preview, shown, false)
	case "ink_ready":
		if b.revision == 0 {
			motion = newMotion(b.screen, next.Marks[len(next.Marks)-1], shown, true)
		}
	}
	const frame = time.Second / 60
	duration := max(motion.duration, transition.duration)
	if duration > frame {
		start := time.Now()
		tick := time.NewTicker(frame)
		defer tick.Stop()
		// A speech hold can begin after the first grant. Recheck on
		// the action worker before each new frame and the final commit.
		// Hold time is outside the animation clock. Reacquire a grant
		// after release, so back-to-back holds cannot skip the second one.
		first := true
		for {
			before := time.Now()
			held, err := inputgate.BeforeDispatch(ctx)
			if err != nil {
				return err
			}
			if !b.valid(ctx) {
				return errDisplayChanged
			}
			if held {
				start = start.Add(time.Since(before))
				tick.Reset(frame)
				continue
			}
			elapsed := time.Since(start) + frame
			if transition.slot != 0 && first {
				elapsed = min(elapsed, duration/2)
			}
			if elapsed >= duration {
				break
			}
			var scene ink.Scene
			if transition.slot != 0 {
				scene = transition.at(b.scene, next, elapsed)
			} else {
				tip := motion.at(elapsed)
				scene = ink.Scene{Marks: b.scene.Marks, Preview: &tip}
			}
			if err := b.Paint(ctx, b.screen, scene, b.epoch); err != nil {
				return err
			}
			clock.painted()
			first = false
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick.C:
			}
		}
	}
	if err := b.Paint(ctx, b.screen, next, b.epoch); err != nil {
		return err
	}
	if status != "ink_cancel" {
		clock.painted()
	}
	return nil
}
