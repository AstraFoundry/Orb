package computer

import (
	"context"
	"sync/atomic"
	"time"
)

// InputActivity contains monotonic timestamps only. Zero means no event
// since the monitor started. Key values and pointer coordinates stay local.
type InputActivity struct {
	Now, Pointer, Keyboard, Click time.Duration
	Held                          bool
}

// ActivityGuard is part of the session's serialized input lane. AUV can poll
// the active scope concurrently, including during a long drag.
type ActivityGuard struct {
	Activity        func() InputActivity
	approvedPointer atomic.Uint64
	pointerActive   atomic.Bool
}

func (g *ActivityGuard) pointerGeneration() uint64 {
	if g.Activity == nil {
		return 0
	}
	return uint64(g.Activity().Pointer)
}

func (g *ActivityGuard) activityChanged() bool {
	return g.pointerActive.Load() && g.approvedPointer.Load() != g.pointerGeneration()
}

func (g *ActivityGuard) endActivity() {
	g.pointerActive.Store(false)
}

func pointerAction(op string) bool {
	switch op {
	case "click", "double_click", "right_click", "drag":
		return true
	}
	return false
}

// Adapt Skydive's Pointer, Keyboard and Click Quiet Period scopes. The
// durations are Orb policy. A pause only covers an event already observed
// or explicitly approved. A new conflict invalidates that approval.
func (a InputActivity) quietPeriod(op string) time.Duration {
	var delay time.Duration
	include := func(stamp, duration time.Duration) {
		if stamp != 0 {
			delay = max(delay, duration-max(0, a.Now-stamp))
		}
	}
	include(a.Click, 240*time.Millisecond)
	if pointerAction(op) {
		include(a.Pointer, 120*time.Millisecond)
	}
	switch op {
	case "key", "type", "replace", "select_text", "click", "double_click", "right_click", "drag":
		include(a.Keyboard, 160*time.Millisecond)
	}
	return delay
}

func (g *ActivityGuard) guardActivity(ctx context.Context, op string) string {
	if g.Activity == nil {
		return ""
	}
	g.pointerActive.Store(pointerAction(op))
	a := g.Activity()
	if a.Held || g.activityChanged() {
		return focusChanged
	}
	if delay := a.quietPeriod(op); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return "interrupted"
		case <-timer.C:
		}
	}
	return ""
}
