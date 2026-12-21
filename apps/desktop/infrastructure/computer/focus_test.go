package computer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"orb.local/core/inputgate"
)

func TestReviewedVisibleWindow(t *testing.T) {
	for _, mode := range []string{"accept", "decline", "changed-during-snapshot", "changed-before-review", "changed-after-review", "interrupted", "other-window", "other-app", "takeover", "held", "restart", "prime", "prime-replaced", "stale-click"} {
		t.Run(mode, func(t *testing.T) {
			d := fixture()
			target := FocusTarget{Front: 10, PID: 20, ID: d.w.ID, App: d.w.App, Name: "Mail", Title: "Draft", X: d.w.X, Y: d.w.Y, W: d.w.W, H: d.w.H}
			var reviews, activations int
			var input uint64
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			s := Session{Driver: d, InputGeneration: func() uint64 { return input }, Visible: func(context.Context) FocusTarget { return target }}
			s.Activate = func(_ context.Context, got FocusTarget) bool {
				activations++
				if got != target {
					t.Fatal("activated a different window")
				}
				if mode == "other-window" {
					d.w.ID++
				}
				if mode == "other-app" {
					d.w.App = "Editor"
				}
				target = FocusTarget{}
				return true
			}
			s.Review = func(_ context.Context, r Review) bool {
				reviews++
				if r.Op != "focus" {
					return true
				}
				if r.App != "Mail" || r.Detail != "Draft" {
					t.Fatal(r)
				}
				s.ApproveInput()
				switch mode {
				case "decline":
					return false
				case "interrupted":
					cancel()
				case "takeover":
					input++
				case "changed-after-review":
					target.Title = "Different"
				case "restart":
					s.Start(false)
				}
				return true
			}
			if mode == "held" {
				ctx = inputgate.With(ctx, func(context.Context) (bool, error) { target.PID++; return true, nil })
			}
			s.Start(strings.HasPrefix(mode, "prime"))
			defer s.Stop()
			_, err := s.TrackScreen(ctx, func() ([]byte, error) {
				if mode == "changed-during-snapshot" {
					target.ID++
				}
				return []byte{1}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "changed-before-review" {
				target.X++
			}
			if strings.HasPrefix(mode, "prime") {
				if mode == "prime-replaced" {
					target.ID++
					target.Front = target.PID
				}
				r := s.Step(ctx, step{Op: "prime"})
				if activations != 0 || reviews != 0 || r.Frame != "" {
					t.Fatal("automatic focus or unrelated frame")
				}
				if mode == "prime-replaced" && s.Step(ctx, step{Op: "observe"}).Status != focusChanged {
					t.Fatal("automatic read discarded the screen binding")
				}
				return
			}
			r := s.Step(ctx, step{Op: "observe"})
			switch mode {
			case "accept", "stale-click":
				if r.Frame == "" || r.Status != "observed" || reviews != 1 || activations != 1 || d.actions != 0 {
					t.Fatal(r, reviews, activations)
				}
				if mode == "stale-click" {
					target.ID = 90
					d.w.ID++
				}
				r = s.Step(ctx, step{Op: "click", Target: 2, Frame: r.Frame})
				if mode == "accept" && (reviews != 2 || d.actions != 1) || mode == "stale-click" && (reviews != 1 || d.actions != 0) || activations != 1 {
					t.Fatal(r, reviews, activations, d.actions)
				}
			default:
				if r.Frame != "" || d.actions != 0 || (activations != 0 && mode != "other-window" && mode != "other-app") {
					t.Fatal(r, activations)
				}
				if mode == "decline" && !strings.HasPrefix(r.Status, "declined") {
					t.Fatal(r)
				}
			}
		})
	}
}

func TestScreenshotWindowAlreadyFocused(t *testing.T) {
	for _, mode := range []string{"same", "user-focused", "replaced", "changed-during-read"} {
		t.Run(mode, func(t *testing.T) {
			d := fixture()
			target := FocusTarget{Front: 20, PID: 20, ID: d.w.ID, App: d.w.App, Name: "Mail", X: d.w.X, Y: d.w.Y, W: d.w.W, H: d.w.H}
			if mode == "user-focused" {
				target.Front = 10
			}
			s := Session{Driver: d, Visible: func(context.Context) FocusTarget { return target }, Activate: func(context.Context, FocusTarget) bool { t.Fatal("unrequested activation"); return false }}
			s.Start(false)
			defer s.Stop()
			_, err := s.TrackScreen(t.Context(), func() ([]byte, error) { return []byte{1}, nil })
			if err != nil {
				t.Fatal(err)
			}
			target.Front = 20
			switch mode {
			case "replaced":
				target.ID++
			case "changed-during-read":
				d.w.ID++
			}
			r := s.Step(t.Context(), step{Op: "observe"})
			if (r.Status == "observed") != (mode == "same" || mode == "user-focused") {
				t.Fatal(r.Status)
			}
		})
	}
}

func TestButtonPressNeverReplaysUncertainInput(t *testing.T) {
	w := fixture().w
	uncertain := errors.New("no receipt")
	presses := 0
	d := AUV{Path: "unused", PressButton: func(_ context.Context, got Window, it Item) error {
		presses++
		if got.ID != w.ID || it.ID != 2 || it.Label != "Send" {
			t.Fatal("incorrect target")
		}
		return uncertain
	}}
	p := step{Op: "click", Target: 2}
	if err := d.Invoke(t.Context(), w, p); !errors.Is(err, uncertain) || presses != 1 {
		t.Fatalf("got %v after %d presses", err, presses)
	}
	d.Takeover = func() bool { return true }
	if err := d.Invoke(t.Context(), w, p); err == nil || presses != 1 {
		t.Fatal("pressed again after takeover")
	}
}

func TestLaunchRequiresReviewedApplication(t *testing.T) {
	for _, mode := range []string{"accept", "off", "decline", "takeover", "restart", "substitution", "held", "unverified", "missing", "path", "mixed"} {
		t.Run(mode, func(t *testing.T) {
			d := fixture()
			target := AppTarget{Front: 1, Name: "Safari", Bundle: "com.apple.Safari", Path: "/Applications/Safari.app"}
			var generation uint64
			reviews, opens := 0, 0
			s := Session{Driver: d, InputGeneration: func() uint64 { return generation }}
			s.ResolveApp = func(context.Context, string) AppTarget {
				if mode == "missing" {
					return AppTarget{}
				}
				return target
			}
			s.Review = func(_ context.Context, r Review) bool {
				reviews++
				if r.Op != "open_app" || r.App != target.Name || r.Detail != target.Path {
					t.Fatal(r)
				}
				s.ApproveInput()
				switch mode {
				case "takeover":
					generation++
				case "restart":
					s.Start(false)
				case "substitution":
					target.Path += "2"
				}
				return mode != "decline"
			}
			s.OpenApp = func(_ context.Context, got AppTarget, gen uint64) bool {
				if got != target || generation != gen {
					t.Fatal("unexpected launch")
				}
				opens++
				return mode != "unverified"
			}
			if mode != "off" {
				s.Start(false)
			}
			defer s.Stop()
			ctx := t.Context()
			if mode == "held" {
				ctx = inputgate.With(ctx, func(context.Context) (bool, error) { target.Front++; return true, nil })
			}
			p := step{Op: "open_app", Query: "Safari"}
			if mode == "path" {
				p.Query = target.Path
			}
			if mode == "mixed" {
				p.Key = "save"
			}
			result := s.Step(ctx, p)
			if (result.Status == "app_frontmost") != (mode == "accept") || (opens == 1) != (mode == "accept" || mode == "unverified") || d.reads != 0 || d.actions != 0 || result.Frame != "" {
				t.Fatal(result, opens, d.reads, d.actions)
			}
			if (reviews == 0) != (mode == "path" || mode == "off" || mode == "missing" || mode == "mixed") {
				t.Fatal("unexpected review", reviews)
			}
		})
	}
}
