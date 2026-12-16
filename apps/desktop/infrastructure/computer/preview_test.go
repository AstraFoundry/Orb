package computer

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestPreviewRequiresSameLiveWindow(t *testing.T) {
	for _, tc := range []string{"on demand", "stale", "sharing off", "changed lease", "revoked", "fast", "wrong front", "wrong token", "secure", "window", "moved", "title", "controls", "error", "oversize", "expired", "timeout", "secure after", "cancel", "stop", "restart", "success"} {
		t.Run(tc, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				lease := uint64(1)
				if tc == "sharing off" {
					lease = 0
				}
				s := Session{Driver: d, Sharing: func() uint64 { return lease }}
				if tc == "fast" || tc == "wrong front" {
					s.Front = func(context.Context, Window) bool { return tc == "fast" }
				}
				s.Start(tc != "on demand")
				defer s.Stop()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc == "secure" {
					d.w.NoPreview = true
				}
				frame := s.Step(ctx, step{Op: "observe"}).Frame
				before := s.last
				if tc == "stale" {
					s.observed = s.observed.Add(-time.Second)
				}
				if tc == "changed lease" {
					lease += 2
				}
				if frame == "" {
					t.Fatal("missing view")
				}
				if tc == "wrong token" {
					frame += "x"
				}
				if tc == "window" {
					d.w.ID++
				}
				if tc == "expired" {
					s.last = s.last.Add(-4 * time.Minute)
				}
				if tc == "moved" {
					d.w.X++
				}
				if tc == "title" {
					d.w.Name = "new tab"
				}
				got := s.Preview(ctx, frame, func(c context.Context, w Window) ([]byte, error) {
					switch tc {
					case "success", "fast":
					case "revoked":
						lease++
					case "timeout":
						<-c.Done()
					case "restart":
						s.Start(true)
					case "stop":
						s.Stop()
					case "cancel":
						cancel()
					case "controls":
						d.w.Items[0].Value = "changed"
					case "secure after":
						d.w.NoPreview = true
					case "error":
						return []byte("partial"), errors.New("failed")
					case "oversize":
						return make([]byte, (2<<20)+1), nil
					default:
						t.Fatal("capture attempted without matching live observation")
					}
					return []byte("image"), nil
				})
				if tc == "success" || tc == "fast" {
					if tc == "fast" && d.reads != 2 {
						t.Fatal("repeated full preflight")
					}
					if s.Preview(ctx, frame, nil) != nil {
						t.Fatal("preview replay")
					}
					if string(got) != "image" || frame != s.frame || s.last != before {
						t.Fatal("changed action token or expiry")
					}
					if r := s.Step(ctx, step{Op: "highlight", Target: 1, Frame: frame}); r.Status != "highlighted" {
						t.Fatal(r.Status)
					}
				} else if len(got) != 0 {
					t.Fatal("released invalid image")
				}
			})
		})
	}
}

func TestPreviewMatchesExactlyWhatWasIssuedAndAnyFocus(t *testing.T) {
	d := fixture()
	before := d.w
	after, _ := d.Read(t.Context())
	after.Items[0].Label = "Changed"
	if matchesPreview(before, after, "") || !matchesPreview(before, after, "Send") || same(before, after) {
		t.Fatal("preview and input checks conflated")
	}
	after.Items[0].Focused = true
	if matchesPreview(before, after, "Send") {
		t.Fatal("missed focus change outside search")
	}
	after.Items[0].Focused = false
	after.Items[1].X++
	if matchesPreview(before, after, "Send") {
		t.Fatal("moved target")
	}
}

func TestUnrelatedTextMayChangeForMarksButNeverInput(t *testing.T) {
	for _, op := range []string{"click", "highlight"} {
		d := fixture()
		s := Session{Driver: d}
		s.Start(false)
		view := s.Step(t.Context(), step{Op: "observe", Query: "Send"})
		d.w.Items[0].Label = "Changed"
		got := s.Step(t.Context(), step{Op: op, Target: 1, Frame: view.Frame})
		s.Stop()
		if op == "highlight" && (got.Status != "highlighted" || d.actions != 1) || op == "click" && (got.Status != "screen_changed: observe again" || d.actions != 0) {
			t.Fatal(op, got.Status)
		}
	}
}

func TestDroppedPreviewAdaptsOnlySameWindowNavigation(t *testing.T) {
	for _, mode := range []string{"repaint", "cancel", "expired", "other window", "renewed sharing", "different action", "secure", "new session"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				lease := uint64(1)
				s := Session{Driver: d, Review: func(context.Context, Review) bool { return true }, Sharing: func() uint64 { return lease }, Front: func(context.Context, Window) bool { return true }}
				s.Start(true)
				defer s.Stop()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				frame := s.Step(ctx, step{Op: "observe"}).Frame
				image := s.Preview(ctx, frame, func(context.Context, Window) ([]byte, error) {
					d.w.Items[1].Label = "Changed"
					d.w.NoPreview = mode == "secure"
					return []byte("discard"), nil
				})
				if len(image) != 0 {
					t.Fatal("stale picture")
				}
				if mode == "secure" {
					s.lane.Lock()
					d.w.NoPreview = false
					s.lane.Unlock()
				}
				p := step{Op: "key", Key: "down"}
				want := 180 * time.Millisecond
				switch mode {
				case "repaint":
					want = 650 * time.Millisecond
				case "cancel":
					want = 80 * time.Millisecond
				case "expired":
					time.Sleep(46 * time.Second)
				case "other window":
					d.w.ID++
				case "renewed sharing":
					lease += 2
				case "different action":
					p.Key = "return"
				case "new session":
					s.Start(true)
				}
				p.Frame = s.Step(ctx, step{Op: "observe"}).Frame
				if mode == "cancel" {
					time.AfterFunc(want, cancel)
				}
				start := time.Now()
				result := s.Step(ctx, p)
				if elapsed := time.Since(start); elapsed != want || d.actions != 1 {
					t.Fatal(mode, elapsed, d.actions, result.Status)
				}
				if mode == "cancel" && (result.Status != "interrupted" || result.Frame != "") {
					t.Fatal(result)
				}
			})
		})
	}
}

// A poll that starts between the tool response and the corresponding
// picture used to occupy the single driver lane for a full tree walk.
func TestLiveSamplingYieldsToOneFreshPreview(t *testing.T) {
	for _, mode := range []string{"requested", "expired", "revoked", "protected"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				d.w.NoPreview = mode == "protected"
				lease := uint64(1)
				s := Session{Driver: d, Sharing: func() uint64 { return lease }}
				s.Start(true)
				defer s.Stop()
				synctest.Wait()
				reads := func() int {
					s.lane.Lock()
					defer s.lane.Unlock()
					return d.reads
				}
				frame := s.Step(t.Context(), step{Op: "observe"}).Frame
				if mode == "revoked" {
					s.mu.Lock()
					lease += 2
					s.mu.Unlock()
				}
				time.Sleep(510 * time.Millisecond)
				synctest.Wait()
				want := 1
				if mode == "revoked" || mode == "protected" {
					want++
				}
				if reads() != want {
					t.Fatalf("polls before capture = %d, want %d", reads()-1, want-1)
				}
				if mode == "expired" {
					time.Sleep(previewAge - 500*time.Millisecond)
				}
				preview := func() []byte {
					return s.Preview(t.Context(), frame, func(context.Context, Window) ([]byte, error) { return []byte("image"), nil })
				}
				if got := preview(); (len(got) > 0) != (mode == "requested") || len(preview()) != 0 {
					t.Fatal("unexpected preview", got)
				}
				before := reads()
				time.Sleep(500 * time.Millisecond)
				synctest.Wait()
				if reads() != before+1 {
					t.Fatalf("sampling did not resume: %d -> %d", before, reads())
				}
			})
		})
	}
}
