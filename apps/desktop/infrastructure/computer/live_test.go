package computer

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLivePictureLifecycle(t *testing.T) {
	for _, mode := range []string{"valid", "off", "protected", "expired", "dismissal", "manual", "revoke", "return", "during encode", "during capture input", "during capture action", "other title", "other geometry", "late", "stop"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				var lease, epoch, input atomic.Uint64
				if mode != "off" {
					lease.Store(1)
				}
				if mode == "protected" {
					d.w.NoPreview = true
				}
				captured := 0
				var buf bytes.Buffer
				if e := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 30, 10)), nil); e != nil {
					t.Fatal(e)
				}
				s := Session{Driver: d, Sharing: lease.Load, OverlayRevision: epoch.Load, InputGeneration: input.Load, Front: func(context.Context, Window) bool { return true }}
				s.LiveCapture = func(ctx context.Context, w Window) ([]byte, error) {
					captured++
					switch mode {
					case "during encode":
						lease.Add(2)
					case "during capture input":
						input.Add(1)
					case "during capture action":
						s.ForgetPicture()
					case "late":
						<-ctx.Done()
					}
					return buf.Bytes(), nil
				}
				s.Start(true)
				defer s.Stop()
				synctest.Wait()
				time.Sleep(510 * time.Millisecond)
				synctest.Wait()
				switch mode {
				case "off", "protected":
					if captured != 0 {
						t.Fatal("unauthorized capture")
					}
				case "expired":
					s.latest.started = s.latest.started.Add(-time.Second)
				case "manual":
					input.Add(1)
				case "dismissal":
					epoch.Add(1)
				case "revoke":
					lease.Add(1)
					s.ForgetPicture()
				case "return":
					lease.Add(2)
				case "other title":
					d.w.Title = "second"
				case "other geometry":
					d.w.Y++
				case "stop":
					s.Stop()
				case "late":
					time.Sleep(800 * time.Millisecond)
					synctest.Wait()
				}
				data := s.LiveFrame(t.Context())
				if mode != "valid" {
					if len(data) != 0 {
						t.Fatal("stale frame escaped")
					}
					return
				}
				if !bytes.Equal(data, buf.Bytes()) || s.frame != "" {
					t.Fatal("live read issued input or lost picture")
				}
				frame := s.Step(t.Context(), step{Op: "observe"}).Frame
				got := s.Preview(t.Context(), frame, s.LiveCapture)
				if !bytes.Equal(got, data) || captured != 1 {
					t.Fatal("did not reuse current picture", captured)
				}
				if len(s.Preview(t.Context(), frame, s.LiveCapture)) > 0 {
					t.Fatal("repeated image")
				}
			})
		})
	}
}

func TestLivePictureDuringReview(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		var buf bytes.Buffer
		if e := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 3, 2)), nil); e != nil {
			t.Fatal(e)
		}
		s := Session{Driver: d, Sharing: func() uint64 { return 1 }, Front: func(context.Context, Window) bool { return true },
			LiveCapture: func(context.Context, Window) ([]byte, error) { return buf.Bytes(), nil }}
		s.Start(true)
		defer s.Stop()
		ctx := t.Context()
		s.Review = func(context.Context, Review) bool {
			synctest.Wait()
			time.Sleep(time.Second)
			synctest.Wait()
			if len(s.LiveFrame(ctx)) == 0 || s.frame != "" {
				t.Fatal("review stopped capture or granted input")
			}
			return true
		}
		view := s.Step(ctx, step{Op: "observe"})
		s.Step(ctx, step{Op: "key", Frame: view.Frame, Key: "right"})
		if d.actions != 1 || len(s.LiveFrame(ctx)) != 0 {
			t.Fatal("pre-dispatch picture survived input")
		}
	})
}

func TestNextFrameCannotCrossSharingToggle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 32, 24)), nil); err != nil {
			t.Fatal(err)
		}
		var lease atomic.Uint64
		lease.Store(1)
		s := Session{Driver: d, Sharing: lease.Load, Front: func(context.Context, Window) bool { return true }, LiveCapture: func(context.Context, Window) ([]byte, error) { return buf.Bytes(), nil }}
		s.Start(true)
		defer s.Stop()
		received := make(chan []byte, 1)
		go func() { received <- s.NextFrame(t.Context()) }()
		synctest.Wait()
		lease.Add(1)
		s.ForgetPicture()
		lease.Add(1)
		if len(<-received) != 0 {
			t.Fatal("a wait crossed a revoked sharing grant")
		}
		if !bytes.Equal(s.NextFrame(t.Context()), buf.Bytes()) {
			t.Fatal("no fresh sample on new grant")
		}
	})
}

func TestLiveSamplerYieldsDuringForegroundRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		s := Session{Driver: d, Sharing: func() uint64 { return 1 }, Front: func(context.Context, Window) bool { return true }}
		s.LiveCapture = func(context.Context, Window) ([]byte, error) { return nil, nil }
		s.Start(true)
		defer s.Stop()
		synctest.Wait()
		frame := s.Step(t.Context(), step{Op: "observe"}).Frame
		time.Sleep(510 * time.Millisecond)
		synctest.Wait()
		if d.reads != 1 {
			t.Fatal("automatic walk during one-shot preview", d.reads)
		}
		got := s.Preview(t.Context(), frame, func(context.Context, Window) ([]byte, error) {
			time.Sleep(600 * time.Millisecond)
			synctest.Wait()
			if d.reads != 1 {
				t.Fatal("automatic walk during foreground capture", d.reads)
			}
			return []byte("image"), nil
		})
		if len(got) == 0 {
			t.Fatal("missing picture")
		}
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if d.reads != 3 {
			t.Fatal("expected validation then next live poll", d.reads)
		}
	})
}

func TestPreviewInvalidationDuringCapture(t *testing.T) {
	for _, mode := range []string{"takeover", "dismiss", "switch back"} {
		t.Run(mode, func(t *testing.T) {
			var input, epoch, lease atomic.Uint64
			lease.Store(1)
			s := Session{Driver: fixture(), Sharing: lease.Load, InputGeneration: input.Load, OverlayRevision: epoch.Load}
			s.Start(true)
			defer s.Stop()
			frame := s.Step(t.Context(), step{Op: "observe"}).Frame
			got := s.Preview(t.Context(), frame, func(context.Context, Window) ([]byte, error) {
				switch mode {
				case "takeover":
					input.Add(1)
				case "dismiss":
					epoch.Add(1)
				case "switch back":
					lease.Add(2)
				}
				return []byte("stale image"), nil
			})
			if len(got) != 0 || s.picturedLease != 0 {
				t.Fatal("stale preview was delivered")
			}
		})
	}
}
