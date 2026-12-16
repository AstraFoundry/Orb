package computer

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/inputgate"
)

func TestObservationCannotEraseTakeoverDuringApprovedInput(t *testing.T) {
	for _, op := range []string{"prime", "observe"} {
		t.Run(op, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := fixture()
				var input atomic.Uint64
				input.Store(12)
				s := Session{Driver: d, InputGeneration: input.Load}
				s.Start(true)
				defer s.Stop()
				ctx := t.Context()
				frame := s.Step(ctx, step{Op: "observe"}).Frame
				if s.InputChanged() {
					t.Fatal("initial sample was not recorded")
				}
				s.Review = func(context.Context, Review) bool {
					input.Add(1)
					s.ApproveInput()
					return true
				}
				atGate := make(chan struct{})
				resume := make(chan struct{})
				result := make(chan Result, 1)
				next := make(chan Result, 1)
				gate := inputgate.With(ctx, func(context.Context) (bool, error) {
					close(atGate)
					<-resume
					return false, nil
				})
				go func() { result <- s.Step(gate, step{Op: "key", Key: "right", Frame: frame}) }()
				<-atGate
				input.Add(1)
				queued := make(chan struct{})
				go func() {
					close(queued)
					next <- s.Step(ctx, step{Op: op})
				}()
				<-queued
				if !s.InputChanged() {
					t.Fatal("queued observation reset takeover")
				}
				close(resume)
				got := <-result
				if fresh := <-next; fresh.Status != "observed" || s.InputChanged() {
					t.Fatal("new observation did not acquire the idle lane", fresh)
				}
				if !strings.HasPrefix(got.Status, "user_takeover") || d.actions != 0 {
					t.Fatal(got.Status, d.actions)
				}
			})
		})
	}
}

func TestUserInputInvalidatesCachedWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		var input atomic.Uint64
		s := Session{Driver: d, InputGeneration: input.Load}
		s.Start(true)
		defer s.Stop()
		synctest.Wait()
		time.Sleep(510 * time.Millisecond)
		synctest.Wait()
		if d.reads != 1 {
			t.Fatal(d.reads)
		}
		input.Add(1)
		d.w.Items[0].Label = "Different view"
		view := s.Step(t.Context(), step{Op: "prime"})
		if d.reads != 2 || view.Items[0].Label != "Different view" || s.InputChanged() {
			t.Fatal("stale background sample", d.reads, view)
		}
	})
}

func TestAutomaticScrollRetainsObservedGeneration(t *testing.T) {
	for _, takeover := range []bool{false, true} {
		d := fixture()
		var input atomic.Uint64
		input.Store(3)
		s := Session{Driver: d, InputGeneration: input.Load}
		s.Start(false)
		ctx := t.Context()
		view := s.Step(ctx, step{Op: "observe"})
		s.Review = func(context.Context, Review) bool { return true }
		if takeover {
			input.Add(1)
		}
		got := s.Step(ctx, step{Op: "scroll_down", Target: 1, Frame: view.Frame})
		s.Stop()
		if takeover != strings.HasPrefix(got.Status, "user_takeover") || takeover != (d.actions == 0) {
			t.Fatal(got.Status, d.actions)
		}
	}
}

func TestTakeoverDuringPacingSkipsRevalidation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := fixture()
		var input atomic.Uint64
		s := Session{Driver: d, InputGeneration: input.Load}
		s.Start(false)
		defer s.Stop()
		s.Review = func(context.Context, Review) bool { s.ApproveInput(); return true }
		s.Pace = func() time.Duration {
			time.AfterFunc(55*time.Millisecond, func() { input.Add(1) })
			return 550 * time.Millisecond
		}
		frame := s.Step(t.Context(), step{Op: "observe"}).Frame
		start := time.Now()
		got := s.Step(t.Context(), step{Op: "click", Target: 2, Frame: frame})
		if !strings.HasPrefix(got.Status, "user_takeover") || d.reads != 2 || d.actions != 0 || time.Since(start) > 55*time.Millisecond+takeoverInterval {
			t.Fatal(got.Status, d.reads, d.actions, time.Since(start))
		}
	})
}
