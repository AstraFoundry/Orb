package computer

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"orb.local/core/ink"
	"orb.local/core/protocol"
)

func TestStrokeMotionSkipsShownPrefixAndLiftDistance(t *testing.T) {
	d := Display{W: 2000, H: 1000}
	s := ink.Stroke{Tool: "pen", Points: []ink.Point{{X: 0}, {X: 100}, {X: 200}, {Move: true, X: 800, Y: 700}, {X: 800, Y: 900}}}
	before := slices.Clone(s.Points)
	m := newMotion(d, s, 2, true)
	if !slices.Equal(m.distance, []float64{0, 0, 200, 200, 400}) || m.duration > 350*time.Millisecond {
		t.Fatal(m)
	}
	a := m.at(m.duration / 4)
	b := m.at(3 * m.duration / 4)
	if len(a.Points) != 3 || a.Points[2] != (ink.Point{X: 150}) || len(b.Points) != 5 || !b.Points[3].Move || b.Points[4] != (ink.Point{X: 800, Y: 800}) {
		t.Fatal(a, b)
	}
	if !slices.Equal(s.Points, before) || !slices.Equal(m.at(m.duration).Points, s.Points) || newMotion(d, s, 5, true).duration != 0 {
		t.Fatal("path replay or mutation")
	}
}

func TestDisplayPlaybackRestoresPreviousMarks(t *testing.T) {
	for _, mode := range []string{"cancel", "fail", "dismiss"} {
		t.Run(mode, func(t *testing.T) {
			d := Display{ID: 1, W: 2000, H: 1000}
			var epoch uint64
			var frames []ink.Scene
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			board := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return epoch }}
			board.Paint = func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
				frames = append(frames, s)
				if s.Preview != nil {
					switch mode {
					case "cancel":
						cancel()
					case "fail":
						return errors.New("lost panel")
					case "dismiss":
						epoch++
					}
				}
				return nil
			}
			frame := board.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
			if got := board.Step(ctx, step{Op: protocol.DisplayInk, Frame: frame, Ink: &ink.Update{ID: "saved", Phase: "ready", Tool: "pen", Path: "5,5"}}); got.Status != "ink_ready" {
				t.Fatal(got)
			}
			frame = board.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
			draw := step{Op: protocol.DisplayInk, Frame: frame, Ink: &ink.Update{ID: "new", Phase: "ready", Tool: "pen", Path: "0,0 900,900"}}
			if got := board.Step(ctx, draw); got.Status == "ink_ready" {
				t.Fatal("accepted interrupted draw")
			}
			if len(frames) < 2 || frames[1].Preview == nil || len(board.scene.Marks) != 1 || board.scene.Preview != nil || board.frame != "" {
				t.Fatal("invalid rollback")
			}
			if mode == "dismiss" {
				if len(frames) != 2 {
					t.Fatal("reopened dismissed panel")
				}
			} else if len(frames) != 3 || len(frames[2].Marks) != 1 || frames[2].Preview != nil {
				t.Fatal("did not restore old ink")
			}
		})
	}
}
