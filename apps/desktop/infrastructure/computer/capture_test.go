package computer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestCaptureRequiresCompleteStableWindow(t *testing.T) {
	for _, op := range []string{"snapshot", "record"} {
		for _, change := range []string{"protected", "protection during review", "text during review", "title during review"} {
			t.Run(op+"/"+change, func(t *testing.T) {
				d := fixture()
				d.w.Items = append(d.w.Items, Item{ID: 3, Role: "AXStaticText", Label: "caption"})
				d.w.NoPreview = change == "protected"
				reviews := 0
				s := Session{Driver: d, Review: func(context.Context, Review) bool {
					reviews++
					switch change {
					case "protection during review":
						d.w.NoPreview = true
					case "text during review":
						d.w.Items[2].Label = "private"
					case "title during review":
						d.w.Title = "other"
					}
					return true
				}, Capture: func(context.Context, Window, bool) (string, error) {
					t.Fatal("captured a protected or changed view")
					return "", nil
				}}
				s.Start(false)
				defer s.Stop()
				before := s.Step(t.Context(), step{Op: "observe"})
				res := s.Step(t.Context(), step{Frame: before.Frame, Op: op})
				if change == "protected" {
					if reviews != 0 || !strings.HasPrefix(res.Status, "capture_unavailable") {
						t.Fatal(res)
					}
				} else if reviews != 1 || !strings.HasPrefix(res.Status, "user_takeover_or_screen_changed") {
					t.Fatal(res)
				}
			})
		}
	}
}

func TestRunCaptureStopsOnTakeoverAndWaitsForEncoder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		finished := false
		err := runCapture(t.Context(), func() bool { return time.Since(now) < 100*time.Millisecond }, func(ctx context.Context) error {
			<-ctx.Done()
			time.Sleep(20 * time.Millisecond)
			finished = true
			return ctx.Err()
		})
		if err == nil || !finished || time.Since(now) != 145*time.Millisecond {
			t.Fatal("encoder still live or late cancellation", err, time.Since(now))
		}
	})
	if err := runCapture(t.Context(), func() bool { return false }, func(context.Context) error { t.Error("started without foreground"); return nil }); err == nil {
		t.Error("missing foreground accepted")
	}
}

func TestPublishCapture(t *testing.T) {
	for _, test := range []string{"verified", "empty", "refused", "canceled", "failed", "collision", "symlink"} {
		t.Run(test, func(t *testing.T) {
			dir := t.TempDir()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			dest := ""
			name, err := publishCapture(ctx, dir, ".mp4", func() bool {
				if test == "canceled" {
					cancel()
				}
				return test != "refused"
			}, func(tmp string) error {
				stage := filepath.Dir(tmp)
				if info, err := os.Stat(stage); err != nil || info.Mode().Perm()&0077 != 0 {
					t.Fatal("staging directory must be private")
				}
				dest = "Orb-" + strings.TrimPrefix(filepath.Base(stage), ".orb-capture-") + ".mp4"
				if test == "collision" {
					if err := os.WriteFile(filepath.Join(dir, dest), []byte("old"), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if test == "symlink" {
					return os.Symlink(filepath.Join(dir, "outside"), tmp)
				}
				data := []byte("new")
				if test == "empty" {
					data = nil
				}
				if err := os.WriteFile(tmp, data, 0644); err != nil {
					return err
				}
				if test == "failed" {
					return errors.New("encoder stopped")
				}
				return nil
			})
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if test == "verified" {
				if err != nil || name != "Downloads/"+dest {
					t.Fatal(name, err)
				}
			} else if err == nil || name != "" {
				t.Fatal("published unverified file", name)
			}
			if test != "verified" && test != "collision" {
				if len(entries) != 0 {
					t.Fatal("left partial file", entries)
				}
				return
			}
			if len(entries) != 1 || entries[0].Name() != dest {
				t.Fatal(entries)
			}
			info, err := entries[0].Info()
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("file is not private")
			}
			got, err := os.ReadFile(filepath.Join(dir, dest))
			want := "new"
			if test == "collision" {
				want = "old"
			}
			if err != nil || string(got) != want {
				t.Fatal(err, string(got))
			}
		})
	}
}

func TestDocumentChangeInvalidatesSameWindow(t *testing.T) {
	d := fixture()
	d.w.Title = "original"
	s := Session{Driver: d, Review: func(context.Context, Review) bool {
		d.w.Title = "another document"
		return true
	}}
	s.Start(false)
	defer s.Stop()
	view := s.Step(t.Context(), step{Op: "observe"})
	before := d.w
	res := s.Step(t.Context(), step{Op: "click", Frame: view.Frame, Target: 2})
	if d.actions != 0 || !strings.HasPrefix(res.Status, "user_takeover_or_screen_changed") || matchesPreview(before, d.w, "") {
		t.Fatal("stale document accepted", res)
	}
}
