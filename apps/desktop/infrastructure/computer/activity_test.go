package computer

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestActivityQuietPeriods(t *testing.T) {
	const now = time.Second
	pointer := InputActivity{Now: now, Pointer: now - 20*time.Millisecond}
	key := InputActivity{Now: now, Keyboard: now - 10*time.Millisecond}
	click := InputActivity{Now: now, Click: now - 40*time.Millisecond}
	for _, op := range []string{"open_app", "focus", "key", "type", "replace", "select_text", "scroll_down", "scroll_up", "click", "double_click", "right_click", "drag"} {
		var wantPointer, wantKey time.Duration
		switch op {
		case "click", "double_click", "right_click", "drag":
			wantPointer = 100 * time.Millisecond
			fallthrough
		case "key", "type", "replace", "select_text":
			wantKey = 150 * time.Millisecond
		}
		if pointer.quietPeriod(op) != wantPointer || key.quietPeriod(op) != wantKey || click.quietPeriod(op) != 200*time.Millisecond {
			t.Errorf("%s: got pointer %s, keyboard %s, click %s", op, pointer.quietPeriod(op), key.quietPeriod(op), click.quietPeriod(op))
		}
	}
	a := InputActivity{Now: now, Pointer: now, Keyboard: now, Click: now}
	if a.quietPeriod("click") != 240*time.Millisecond {
		t.Fatal("overlapping quiet periods must not stack")
	}
	a.Now += time.Second
	if a.quietPeriod("click") != 0 {
		t.Fatal("expired activity is not a veto")
	}
}

func TestActivityMotionNeedsFreshClickIntent(t *testing.T) {
	for _, tc := range []struct {
		name, op               string
		approve, held, deliver bool
	}{
		{"stale click", "click", false, false, false},
		{"explicit approval", "click", true, false, true},
		{"key during motion", "key", false, false, true},
		{"modifier or button held", "key", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				s := Session{Driver: d}
				defer s.Stop()
				var a InputActivity
				s.Activity = func() InputActivity { return a }
				s.Start(false)
				s.Review = func(context.Context, Review) bool {
					if tc.approve {
						s.ApproveInput()
					}
					return true
				}
				view := s.Step(t.Context(), step{Op: "observe"})
				a = InputActivity{Now: time.Second, Pointer: time.Second, Held: tc.held}
				if s.InputChanged() {
					t.Fatal("movement canceled a read-only observation")
				}
				p := step{Op: tc.op, Frame: view.Frame, Target: 2}
				if tc.op == "key" {
					p.Key, p.Target = "right", 0
				}
				start := time.Now()
				got := s.Step(t.Context(), p)
				if tc.deliver != (d.actions == 1) || !tc.deliver && got.Diagnostic != "manual_input" {
					t.Fatalf("actions %d status %s diagnostic %s", d.actions, got.Status, got.Diagnostic)
				}
				if tc.deliver && tc.op == "click" && time.Since(start) < 120*time.Millisecond {
					t.Fatal("approved click raced pointer quiet period")
				}
				if s.InputChanged() {
					t.Fatal("click scope escaped its dispatch")
				}
			})
		})
	}
}

func TestActivityTakeoverDuringPacing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var pointer atomic.Int64
		d := fixture()
		s := Session{Driver: d}
		s.Activity = func() InputActivity { return InputActivity{Now: time.Second, Pointer: time.Duration(pointer.Load())} }
		s.Start(false)
		defer s.Stop()
		s.Review = func(context.Context, Review) bool { s.ApproveInput(); return true }
		s.Pace = func() time.Duration {
			time.AfterFunc(20*time.Millisecond, func() { pointer.Store(int64(time.Second)) })
			return 200 * time.Millisecond
		}
		frame := s.Step(t.Context(), step{Op: "observe"}).Frame
		got := s.Step(t.Context(), step{Op: "click", Target: 2, Frame: frame})
		if !strings.HasPrefix(got.Status, "user_takeover") || d.actions != 0 {
			t.Fatal(got.Status, d.actions)
		}
	})
}

func TestActivityInFlightDrag(t *testing.T) {
	s := Session{}
	var a InputActivity
	s.Activity = func() InputActivity { return a }
	s.ApproveInput()
	defer s.endActivity()
	if status := s.guardActivity(t.Context(), "drag"); status != "" {
		t.Fatal(status)
	}
	a.Pointer = time.Second
	if !s.InputChanged() {
		t.Fatal("AUV would continue after a manual pointer movement")
	}
}

func TestActivityQuietPeriodCancellation(t *testing.T) {
	s := Session{}
	s.Activity = func() InputActivity { return InputActivity{Now: time.Second, Click: time.Second} }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	defer s.endActivity()
	if status := s.guardActivity(ctx, "open_app"); status != "interrupted" {
		t.Fatal(status)
	}
}
