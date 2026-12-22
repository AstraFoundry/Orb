package computer

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/ink"
	"orb.local/core/protocol"
)

func TestSessionTiming(t *testing.T) {
	for _, op := range []string{"click", "focus", "open_app", "decline"} {
		t.Run(op, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				d := fixture()
				s := Session{Driver: d, Pace: func() time.Duration { return 3 * time.Millisecond }}
				s.Review = func(context.Context, Review) bool {
					time.Sleep(7 * time.Millisecond)
					return op != "decline"
				}
				s.Start(false)
				defer s.Stop()
				r := s.Step(ctx, step{Op: "observe"})
				if r.Timing == nil || r.Timing.ElapsedUS <= 0 || *r.Timing != (protocol.ComputerTiming{ElapsedUS: r.Timing.ElapsedUS}) {
					t.Fatal("unexpected observation events", r.Timing)
				}
				p := step{Op: "click", Frame: r.Frame, Target: 1}
				switch op {
				case "focus":
					s.Visible = func(context.Context) FocusTarget {
						return FocusTarget{Front: 1, PID: 2, App: d.w.App, ID: d.w.ID, X: d.w.X, Y: d.w.Y, W: d.w.W, H: d.w.H}
					}
					s.Activate = func(context.Context, FocusTarget) bool { return true }
					p = step{Op: "observe"}
				case "open_app":
					s.ResolveApp = func(context.Context, string) AppTarget {
						time.Sleep(time.Millisecond)
						return AppTarget{Front: 1, Name: "Mail", Bundle: "app.mail", Path: "/Applications/Mail.app"}
					}
					s.OpenApp = func(context.Context, AppTarget, uint64) bool { return true }
					p = step{Op: "open_app", Query: "Mail"}
				}
				got := s.Step(ctx, p)
				dispatch := int64(10000)
				switch op {
				case "decline":
					dispatch = 0
				case "open_app":
					dispatch += 2000 // Resolve twice, outside the review callback.
				}
				c := got.Timing
				if c == nil || c == r.Timing || c.ReviewUS != 7000 || c.DispatchUS != dispatch || c.ElapsedUS < max(c.DispatchUS, c.ReviewUS) || c.FirstPaintUS != 0 || c.LastPaintUS != 0 {
					t.Fatalf("timing=%+v status=%s", c, got.Status)
				}
			})
		})
	}
}

func TestDisplayTimingExcludesFailedPaintAndRollback(t *testing.T) {
	for _, mode := range []string{"commit", "first_failed", "commit_failed"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx := t.Context()
				board := DisplayBoard{
					Current:  func(context.Context) (Display, error) { return Display{ID: 1, W: 200, H: 200}, nil },
					Revision: func() uint64 { return 1 },
				}
				var first, last int64
				var start time.Time
				board.Paint = func(_ context.Context, _ Display, scene ink.Scene, _ uint64) error {
					time.Sleep(2 * time.Millisecond)
					if scene.Preview == nil && len(scene.Marks) == 0 {
						return nil // rollback
					}
					if mode == "first_failed" || mode == "commit_failed" && scene.Preview == nil {
						return errors.New("paint failed")
					}
					last = time.Since(start).Microseconds()
					if first == 0 {
						first = last
					}
					return nil
				}
				frame := board.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
				p := step{Op: protocol.DisplayInk, Frame: frame, Ink: &ink.Update{ID: "path", Tool: "pen", Phase: "ready", Path: "0,0 1000,1000"}}
				start = time.Now()
				got := board.Step(ctx, p)
				c := got.Timing
				if c == nil || c.ElapsedUS != time.Since(start).Microseconds() || c.FirstPaintUS != first || c.LastPaintUS != last || c.DispatchUS != 0 || c.ReviewUS != 0 || (mode == "commit") != (got.Status == "ink_ready") {
					t.Fatalf("timing=%+v expected=%d-%d status=%s", c, first, last, got.Status)
				}
				if mode != "first_failed" && first >= last {
					t.Fatal("expected multiple frames")
				}
			})
		})
	}
}
