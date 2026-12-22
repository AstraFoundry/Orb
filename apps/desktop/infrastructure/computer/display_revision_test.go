package computer

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"

	"orb.local/core/ink"
	"orb.local/core/protocol"
)

// A regression can be invisible if only the last frame is checked. Intercept
// every paint, including fast strokes and a discarded streamed replacement.
func TestSingleLayerRevisionIsAtomic(t *testing.T) {
	for _, geometry := range []string{"100,100 900,100", "red!:100,100 900,100 900,900 100,900 100,100"} {
		synctest.Test(t, func(t *testing.T) {
			ctx := t.Context()
			var frames []ink.Scene
			b := DisplayBoard{Current: func(context.Context) (Display, error) { return Display{ID: 1, W: 1600, H: 1000}, nil }, Revision: func() uint64 { return 1 },
				Paint: func(_ context.Context, _ Display, s ink.Scene, _ uint64) error {
					frames = append(frames, s)
					return nil
				}}
			open := func() string { return b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame }
			send := func(frame, prior string, u ink.Update) {
				t.Helper()
				result := b.Step(ctx, step{Op: protocol.DisplayInk, Frame: frame, PriorInk: prior, Ink: &u})
				if result.Status != "ink_"+u.Phase {
					t.Fatal(result)
				}
			}
			send(open(), "", ink.Update{ID: "original", Tool: "pen", Color: "red", Phase: "ready", Path: geometry})
			if len(frames) == 0 || len(frames[len(frames)-1].Marks) != 1 {
				t.Fatal("missing first drawing")
			}
			if frames[len(frames)-1].Marks[0].Points[0].Fill {
				if len(frames) != 1 {
					t.Fatal("a prefix exposed the unfilled outline")
				}
			} else if len(frames) < 2 || frames[0].Preview == nil {
				t.Fatal("pen strokes need progressive playback")
			}
			before := frames[len(frames)-1].Marks[0]
			frames = nil
			for _, discard := range []bool{true, false} {
				frame := open()
				send(frame, "original", ink.Update{ID: "revision", Tool: "pen", Color: "blue", Phase: "begin", Path: "blue!:110,110 810,110"})
				send(frame, "original", ink.Update{ID: "revision", Phase: "delta", Seq: 1, Path: "810,810"})
				if len(frames) != 0 || len(b.scene.Marks) != 1 || !slices.Equal(before.Points, b.scene.Marks[0].Points) {
					t.Fatal("partial replacement changed the original")
				}
				if discard {
					b.Discard(frame)
					if len(frames) != 0 {
						t.Fatal("discard repainted an untouched frame")
					}
					continue
				}
				send(frame, "original", ink.Update{ID: "revision", Phase: "ready", Seq: 2, Replace: true, Path: "blue!:110,110 810,110 810,810 110,110"})
				b.Discard(frame)
				if len(frames) != 1 || frames[0].Preview != nil || len(frames[0].Marks) != 1 || frames[0].Marks[0].ID != "revision" || len(frames[0].Marks[0].Points) != 4 {
					t.Fatal("replacement must become visible in one complete frame")
				}
			}
		})
	}
}
