package computer

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/ink"
	"orb.local/core/inputgate"
)

func TestInkFrame(t *testing.T) {
	for _, mode := range []string{"complete", "cancel", "compose", "compose and send", "compose during paint", "stop", "retake", "revoked", "changed", "moved", "dismissed", "speech", "after preview", "review", "mixed", "not pictured", "new view"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				var epoch, manual uint64
				var seen []ink.Scene
				lease := uint64(1)
				s := Session{Driver: d, Sharing: func() uint64 { return lease }, OverlayRevision: func() uint64 { return epoch }, InputGeneration: func() uint64 { return manual },
					Review: func(context.Context, Review) bool { epoch++; return true },
					Paint: func(_ context.Context, _ Window, scene ink.Scene, _ uint64) error {
						seen = append(seen, scene)
						return nil
					}}
				if mode == "compose during paint" {
					paint := s.Paint
					s.Paint = func(ctx context.Context, w Window, scene ink.Scene, e uint64) error {
						if scene.Preview != nil {
							s.SetComposing(true)
						}
						return paint(ctx, w, scene, e)
					}
				}
				s.Start(true)
				defer s.Stop()
				ctx := t.Context()
				var reads int
				capture := func(context.Context, Window) ([]byte, error) {
					reads++
					im := image.NewGray(image.Rect(0, 0, 12, 12))
					if mode == "changed" && reads > 1 {
						im.Pix[0] = 255
					}
					var b bytes.Buffer
					if err := jpeg.Encode(&b, im, nil); err != nil {
						t.Fatal(err)
					}
					return b.Bytes(), nil
				}
				f := s.Step(ctx, step{Op: "observe"}).Frame
				if mode != "not pictured" && len(s.Preview(ctx, f, capture)) == 0 {
					t.Fatal("missing proof")
				}
				first := step{Frame: f, Op: "ink", Ink: &ink.Update{ID: "a", Phase: "begin", Tool: "pen", Path: "100,120"}}
				switch mode {
				case "stop":
					s.Stop()
				case "revoked":
					lease += 2
				case "moved":
					s.cached = d.w
					s.sampled = time.Now()
					d.w.X++
				case "dismissed":
					epoch++
				case "retake":
					manual++
				case "speech":
					ctx = inputgate.With(ctx, func(context.Context) (bool, error) { return false, context.Canceled })
				case "mixed":
					first.Op = "click"
					first.Target = 2
				case "review":
					first = step{Frame: f, Op: "click", Target: 2}
				}
				got := s.Step(ctx, first)
				switch mode {
				case "compose", "compose and send", "compose during paint":
					if mode != "compose during paint" {
						s.SetComposing(true)
					}
					if mode == "compose and send" {
						s.SetComposing(false)
					}
					synctest.Wait()
					if len(seen) != 2 || seen[0].Preview == nil || seen[1].Preview != nil || s.board.scene.Preview != nil || s.frame != "" {
						t.Fatal("withdrawal", len(seen), got.Status)
					}
				case "complete", "cancel", "new view", "after preview":
					if len(seen) != 1 || got.Status != "ink_begin" {
						t.Fatal(got)
					}
					if mode == "new view" {
						s.Step(ctx, step{Op: "observe"})
						if len(seen) != 2 || seen[1].Preview != nil {
							t.Fatal(seen)
						}
						return
					}
					if mode == "after preview" {
						epoch++
					}
					phase := "ready"
					if mode == "cancel" {
						phase = "cancel"
					}
					last := step{Op: "ink", Frame: f, Ink: &ink.Update{ID: "a", Phase: phase, Seq: 1}}
					got = s.Step(ctx, last)
					if mode == "after preview" {
						if len(seen) != 1 || !strings.HasPrefix(got.Status, "screen_changed") {
							t.Fatal(got)
						}
						return
					}
					s.Step(ctx, last)
					if got.Status != "ink_"+phase || phase == "ready" && (len(seen) != 1 || len(s.board.scene.Marks) != 1) || phase == "cancel" && (len(seen) != 2 || seen[1].Preview != nil) {
						t.Fatal(got, seen)
					}
					if r := s.Step(ctx, step{Frame: f, Op: "click", Target: 2}); !strings.HasPrefix(r.Status, "screen_changed") {
						t.Fatal(r)
					}
				default:
					if len(seen) != 0 || strings.HasPrefix(got.Status, "ink_") {
						t.Fatal(mode, got)
					}
				}
				if mode == "moved" && (s.cached.ID != 0 || s.frame != "") {
					t.Fatal("stale cache survived")
				}
				if d.actions != 0 {
					t.Fatal("sent physical input")
				}
			})
		})
	}
}

func TestInkChangeOutsideStroke(t *testing.T) {
	base := image.NewGray(image.Rect(0, 0, 640, 480))
	encode := func() []byte {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, base, nil); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	original := encode()
	before := tiles(original)
	view := Window{W: 640, H: 480}
	scene := ink.Scene{Preview: &ink.Stroke{Tool: "pen", Points: []ink.Point{{X: 200, Y: 500}, {X: 800, Y: 600}}, Width: 6}}
	base.Pix[1] = 255
	changed := encode()
	if !before.compatible(tiles(changed), view, scene) {
		t.Fatal("unrelated blinking pixel stopped drawing")
	}
	// A picture proof for a physical action must still require exact equality.
	sum, _ := pictureDigest(original)
	proof := pictureProof{digest: sum, capture: func(context.Context, Window) ([]byte, error) { return changed, nil }}
	if data, _ := proof.check(t.Context(), view); data != nil {
		t.Fatal("physical proof accepted visual change")
	}
	base.Pix[base.PixOffset(620, 450)] = 255
	if !before.compatible(tiles(encode()), view, scene) {
		t.Fatal("distant incidental changes blocked a stable target")
	}
	base.Pix[base.PixOffset(300, 255)] = 255
	if before.compatible(tiles(encode()), view, scene) {
		t.Fatal("distributed changes")
	}
	base.Pix[base.PixOffset(620, 450)] = 0
	base.Pix[1] = 0
	if before.compatible(tiles(encode()), view, scene) {
		t.Fatal("changed drawing region")
	}
	base.Pix[base.PixOffset(300, 255)] = 0
	for x := 0; x < 640; x += 16 {
		base.Pix[x] = 255
	}
	if before.compatible(tiles(encode()), view, scene) {
		t.Fatal("widespread changes accepted")
	}
}

func TestCancelOnlyOwnPreview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		var seen []ink.Scene
		s := Session{Driver: d, Sharing: func() uint64 { return 1 }, Paint: func(_ context.Context, _ Window, v ink.Scene, _ uint64) error {
			seen = append(seen, v)
			return nil
		}}
		s.Start(true)
		defer s.Stop()
		ctx := t.Context()
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 100, 80)), nil); err != nil {
			t.Fatal(err)
		}
		frame := s.Step(ctx, step{Op: "observe"}).Frame
		s.Preview(ctx, frame, func(context.Context, Window) ([]byte, error) { return buf.Bytes(), nil })
		s.Step(ctx, step{Frame: frame, Op: "ink", Ink: &ink.Update{ID: "done", Phase: "ready", Tool: "pen", Path: "1,2 3,4"}})
		s.Step(ctx, step{Frame: frame, Op: "ink", Ink: &ink.Update{ID: "pending", Phase: "begin", Tool: "pen", Path: "5,6"}})
		s.DiscardInk(ctx, "another")
		if len(seen) != 2 || seen[1].Preview == nil {
			t.Fatal("wrong cancellation owner")
		}
		// Hold the same shared lock as a slow foreground tree sample.
		s.lane.RLock()
		done := make(chan struct{})
		go func() {
			s.DiscardInk(ctx, frame)
			close(done)
		}()
		synctest.Wait()
		select {
		case <-done:
		default:
			s.lane.RUnlock()
			t.Fatal("discard blocked behind a read-only sample")
		}
		s.lane.RUnlock()
		s.Step(ctx, step{Frame: frame, Op: "ink", Ink: &ink.Update{ID: "pending", Phase: "ready", Seq: 1}})
		if len(seen) != 3 || seen[2].Preview != nil || len(seen[2].Marks) != 1 || seen[2].Marks[0].ID != "done" {
			t.Fatal("bad recovery", seen)
		}
	})
}
