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
	for i := max(shown, 1); i < len(points); i++ {
		a, b := points[i-1], points[i]
		if !b.Move {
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

// Called on the host action worker. Each AppKit draw is synchronous and the
// main thread never waits for a frame. Only the exact final scene is saved.
// A slow compositor skips intermediate positions instead of building a queue.
func (b *DisplayBoard) paintScene(ctx context.Context, next ink.Scene, status string) error {
	// Hide the original only while presenting a valid replacement.
	// Keep the model scene intact so cancellation can restore it.
	marks := b.scene.Marks
	index := len(next.Marks) - 1
	if b.revision > 0 && (next.Preview != nil || status == "ink_ready") {
		index = b.revision - 1
		marks = slices.Delete(slices.Clone(marks), index, index+1)
		if next.Preview != nil {
			next.Marks = marks
		}
	}
	var motion strokeMotion
	var shown int
	if prev := b.scene.Preview; prev != nil {
		shown = len(prev.Points)
	}
	switch status {
	case "ink_begin", "ink_delta", "ink_resume":
		motion = newMotion(b.screen, *next.Preview, shown, false)
	case "ink_ready":
		motion = newMotion(b.screen, next.Marks[index], shown, true)
	}
	const frame = time.Second / 60
	if motion.duration > frame {
		start := time.Now()
		tick := time.NewTicker(frame)
		defer tick.Stop()
		for elapsed := frame; elapsed < motion.duration; elapsed = time.Since(start) + frame {
			if !b.valid(ctx) {
				return errDisplayChanged
			}
			tip := motion.at(elapsed)
			if err := b.Paint(ctx, b.screen, ink.Scene{Marks: marks, Preview: &tip}, b.epoch); err != nil {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-tick.C:
			}
		}
		// A hold or interruption may have arrived while the local path was
		// playing. Check dispatch again before accepting the terminal frame.
		if _, err := inputgate.BeforeDispatch(ctx); err != nil {
			return err
		}
		if !b.valid(ctx) {
			return errDisplayChanged
		}
	}
	return b.Paint(ctx, b.screen, next, b.epoch)
}
