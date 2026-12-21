package computer

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func skippedControls(r Result) bool {
	return strings.HasPrefix(r.Status, "stale_context:") && r.Frame == "" && len(r.Items) == 0 && r.Surface != 0 && r.Diagnostic != ""
}

type openingWindow struct {
	*desktop
	read func(int) (Window, error)
}

func (d *openingWindow) Read(context.Context) (Window, error) {
	d.reads++
	return d.read(d.reads)
}

func TestExpectedWindowRead(t *testing.T) {
	for _, tc := range []struct {
		mode, status, diagnostic string
		reads                    int
	}{
		{"ready", "observed", "", 1},
		{"pending", "observed", "", 3},
		{"empty", "observed", "", 3},
		{"never", "window_not_ready", "window_pending", 9},
		{"denied", "no_accessible_window", "read_failed", 1},
		{"unbound", "no_accessible_window", "read_failed", 1},
		{"changed", "unexpected_app", "unexpected_app", 1},
		{"owner", "unexpected_app", "unexpected_app", 0},
		{"takeover", "manual_input", "manual_input", 1},
		{"cancel", "interrupted", "", 1},
		{"stop", "interrupted", "", 1},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := &openingWindow{desktop: fixture()}
				owner := d.w.App
				var generation uint64
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				s := Session{Driver: d, ForegroundApp: func() string { return owner }, InputGeneration: func() uint64 { return generation }}
				s.Start(false)
				defer s.Stop()
				switch tc.mode {
				case "owner":
					owner = "Other"
				case "unbound":
					s.ForegroundApp = nil
				}
				d.read = func(n int) (Window, error) {
					if n > 2 && tc.mode != "never" {
						return d.w, nil
					}
					switch tc.mode {
					case "ready":
						return d.w, nil
					case "empty":
						return Window{App: owner}, nil
					case "changed":
						owner = "Other"
					case "denied":
						return Window{}, errors.New("access denied")
					case "takeover":
						generation++
					case "cancel":
						cancel()
					case "stop":
						s.Stop()
					}
					return Window{}, ErrWindowPending
				}
				start := time.Now()
				got := s.Step(ctx, step{Op: "observe", ExpectedApp: d.w.App})
				elapsed := time.Since(start)
				status, _, _ := strings.Cut(got.Status, ":")
				if status != tc.status || got.Diagnostic != tc.diagnostic || d.actions != 0 || d.reads != tc.reads || (got.Frame != "") != (tc.status == "observed") || elapsed > 1500*time.Millisecond || (tc.reads == 1 && elapsed != 0) {
					t.Fatalf("result=%+v reads=%d actions=%d elapsed=%s", got, d.reads, d.actions, elapsed)
				}
			})
		})
	}
}

func TestStaleApprovalCannotAuthorizeNewClick(t *testing.T) {
	d := fixture()
	reviews := 0
	s := Session{Driver: d, Review: func(_ context.Context, r Review) bool {
		reviews++
		if reviews == 1 {
			d.w.Items[1].Label = "Delete"
			return true
		}
		if r.Detail != "Delete" {
			t.Fatal(r.Detail)
		}
		return false
	}}
	s.Start(false)
	defer s.Stop()
	ctx := t.Context()
	f := s.Step(ctx, step{Op: "observe"})
	p := step{Op: "click", Target: 2, Frame: f.Frame}
	got := s.Step(ctx, p)
	if !skippedControls(got) || got.Diagnostic != "controls" {
		t.Fatal(got)
	}
	if stale := s.Step(ctx, p); stale.Diagnostic != "invalid_frame" || reviews != 1 {
		t.Fatal(stale)
	}
	p.Frame = s.Step(ctx, step{Op: "observe", ExpectedApp: d.w.App}).Frame
	if next := s.Step(ctx, p); !strings.HasPrefix(next.Status, "declined") || d.actions != 0 || reviews != 2 {
		t.Fatal(next, d.actions, reviews)
	}
}

func TestWindowPendingBetweenObservationAndDispatch(t *testing.T) {
	for _, mode := range []string{"ready", "takeover", "change", "switch", "other window", "denied"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := &openingWindow{desktop: fixture()}
				var generation uint64
				reviews := 0
				s := Session{Driver: d, ForegroundApp: func() string { return d.w.App }, InputGeneration: func() uint64 { return generation }, Review: func(context.Context, Review) bool { reviews++; return true }}
				s.Start(false)
				defer s.Stop()
				d.read = func(n int) (Window, error) {
					switch n {
					case 2, 4:
						return Window{}, ErrWindowPending
					case 5:
						switch mode {
						case "takeover":
							generation++
						case "change":
							d.w.Items[1].Label = "Delete"
						case "switch":
							return Window{}, ErrUnexpectedApp
						case "other window":
							d.w.ID++
						case "denied":
							return Window{}, errors.New("access removed")
						}
					}
					w := d.w
					w.Items = slices.Clone(w.Items)
					return w, nil
				}
				view := s.Step(t.Context(), step{Op: "observe", ExpectedApp: d.w.App})
				got := s.Step(t.Context(), step{Op: "click", Frame: view.Frame, Target: 2})
				if reviews != 1 || d.reads < 5 || d.actions != 0 && mode != "ready" || mode == "ready" && d.actions != 1 || skippedControls(got) != (mode == "change") {
					t.Fatal(got, d.reads, d.actions, reviews)
				}
			})
		})
	}
}
