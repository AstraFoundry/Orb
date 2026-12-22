package computer

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
	"orb.local/core/protocol"
)

func TestWindowInkAcrossIncidentalChanges(t *testing.T) {
	for _, change := range []string{"none", "distant", "touching", "lease", "epoch", "moved"} {
		synctest.Test(t, func(t *testing.T) {
			d := fixture()
			im := image.NewGray(image.Rect(0, 0, 700, 500))
			var final ink.Scene
			lease, epoch := uint64(1), uint64(1)
			s := Session{Driver: d, Sharing: func() uint64 { return lease }, OverlayRevision: func() uint64 { return epoch }, Paint: func(_ context.Context, _ Window, v ink.Scene, _ uint64) error { final = v; return nil }}
			s.Start(true)
			defer s.Stop()
			ctx := t.Context()
			capture := func(context.Context, Window) ([]byte, error) {
				var b bytes.Buffer
				if err := jpeg.Encode(&b, im, nil); err != nil {
					t.Fatal(err)
				}
				return b.Bytes(), nil
			}
			for i, id := range []string{"one", "two"} {
				if i == 1 {
					switch change {
					case "distant":
						im.Pix[1] = 255
					case "touching":
						im.Pix[im.PixOffset(295, 215)] = 255
					case "lease":
						lease += 2
					case "epoch":
						epoch++
					case "moved":
						d.w.X += 10
					}
				}
				f := s.Step(ctx, step{Op: "observe"}).Frame
				if len(s.Preview(ctx, f, capture)) == 0 {
					t.Fatal("no preview")
				}
				path := []string{"400,400 450,450", "480,480 520,520"}[i]
				res := s.Step(ctx, step{Op: "ink", Frame: f, Ink: &ink.Update{ID: id, Tool: "pen", Phase: "ready", Path: path}})
				if c := res.Timing; res.Status != "ink_ready" || c == nil || c.FirstPaintUS <= 0 || c.FirstPaintUS != c.LastPaintUS || c.LastPaintUS > c.ElapsedUS || c.DispatchUS != 0 {
					t.Fatal(res.Status, c)
				}
			}
			retain := change == "none" || change == "distant"
			if len(final.Marks) == 0 || (len(final.Marks) == 2) != retain || final.Marks[len(final.Marks)-1].ID != "two" || retain && final.Marks[0].ID != "one" || d.actions != 0 {
				t.Fatalf("change=%s marks=%v actions=%d", change, final.Marks, d.actions)
			}
		})
	}
}

func TestPlaybackRechecksSpeechBeforeEveryFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := Display{ID: 1, W: 2000, H: 1000}
		var holds, rendered int
		var start time.Time
		b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return 1 }}
		b.Paint = func(_ context.Context, _ Display, v ink.Scene, _ uint64) error {
			if v.Preview != nil {
				if rendered == 0 {
					start = time.Now()
				}
				rendered++
			}
			return nil
		}
		ctx := inputgate.With(t.Context(), func(context.Context) (bool, error) {
			holds++
			if rendered > 0 {
				return false, context.Canceled
			}
			return false, nil
		})
		f := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
		r := b.Step(ctx, step{Op: protocol.DisplayInk, Frame: f, Ink: &ink.Update{ID: "new", Tool: "pen", Phase: "ready", Path: "0,0 1000,1000"}})
		if rendered != 1 || time.Since(start) > 17*time.Millisecond || holds < 2 || r.Status == "ink_ready" || len(b.scene.Marks) != 0 || b.scene.Preview != nil {
			t.Fatalf("painted %d frames after hold in %s with %d checks, status %s", rendered-1, time.Since(start), holds, r.Status)
		}
	})
}

func TestPlaybackResumesAfterConsecutiveHolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := Display{ID: 1, W: 2000, H: 1000}
		var holds, rendered, committed int
		b := DisplayBoard{Current: func(context.Context) (Display, error) { return d, nil }, Revision: func() uint64 { return 1 }}
		b.Paint = func(_ context.Context, _ Display, scene ink.Scene, _ uint64) error {
			if scene.Preview == nil {
				committed++
				return nil
			}
			if rendered > 0 && holds != 2 {
				t.Fatal("advanced before release")
			}
			rendered++
			return nil
		}
		ctx := inputgate.With(t.Context(), func(context.Context) (bool, error) {
			if rendered > 0 && holds < 2 {
				holds++
				time.Sleep(time.Second)
				return true, nil
			}
			return false, nil
		})
		frame := b.Step(ctx, step{Op: protocol.DisplayBegin}).Frame
		result := b.Step(ctx, step{Op: protocol.DisplayInk, Frame: frame, Ink: &ink.Update{ID: "test", Tool: "pen", Phase: "ready", Path: "0,0 1000,1000"}})
		if result.Status != "ink_ready" || rendered < 50 || committed != 1 || holds != 2 {
			t.Fatalf("holds=%d previews=%d commits=%d result=%v", holds, rendered, committed, result)
		}
	})
}
