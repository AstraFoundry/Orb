package computer

import (
	"context"
	"time"

	"orb.local/core/inputgate"
)

// FocusTarget stays on the host. The window title is for local review only.
// Front is the active process at the time of discovery, which may have
// minimized its last window without giving up application focus.
type FocusTarget struct {
	Front, PID       int
	ID               uint32
	App, Name, Title string
	X, Y, W, H       int
}

func (t FocusTarget) matches(w Window) bool {
	return t.ID != 0 && w.ID == t.ID && w.App == t.App &&
		anchored(t.X, t.W, w.X, w.W) && anchored(t.Y, t.H, w.Y, w.H)
}

type screenTarget struct {
	target  FocusTarget
	at      time.Time
	changed bool
}

// TrackScreen binds an explicit display snapshot to a stable visible window.
// It neither initiates an observation nor grants permission to focus it.
func (s *Session) TrackScreen(ctx context.Context, capture func() ([]byte, error)) ([]byte, error) {
	session := s.current()
	if session == nil || s.Visible == nil {
		return capture()
	}
	before := s.Visible(ctx)
	data, err := capture()
	after := s.Visible(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if session == s.ctx {
		s.screen = screenTarget{}
		if err == nil && ctx.Err() == nil && len(data) > 0 {
			// A changed target during capture cannot name the new window.
			s.screen = screenTarget{target: after, at: time.Now(), changed: before != after}
		}
	}
	return data, err
}

const focusChanged = "user_takeover_or_screen_changed: stop"

// Explicit observations alone may propose a focus transfer. The sampler,
// prime, action validation, and post-action reads always use strict foreground
// reads. In particular a lost window during approval can never be reacquired.
func (s *Session) focusForObservation(ctx, session context.Context, epoch, lease uint64, prime bool) (FocusTarget, string) {
	if s.Visible == nil || s.Activate == nil {
		return FocusTarget{}, ""
	}
	s.mu.Lock()
	bound := s.screen
	if session == s.ctx && !prime {
		s.screen = screenTarget{}
	}
	s.mu.Unlock()
	recent := time.Since(bound.at) < time.Minute
	if prime && !recent {
		return FocusTarget{}, ""
	}
	target := s.Visible(ctx)
	if recent {
		// The user may already have brought that same window forward.
		if target.PID == target.Front {
			bound.target.Front = target.Front
		}
		if bound.changed || bound.target != target {
			return FocusTarget{}, focusChanged
		}
		if target.PID == target.Front {
			return target, ""
		}
	}
	// An automatic read cannot use another foreground window or consume
	// the user's chance to review the captured window.
	if prime {
		return FocusTarget{}, "inactive"
	}
	if target.ID == 0 || target.Front == target.PID {
		return FocusTarget{}, ""
	}
	review := Review{App: target.Name, Op: "focus", Detail: target.Title}
	if !s.requestReview(ctx, session, review) {
		if ctx.Err() != nil || session.Err() != nil {
			return FocusTarget{}, "interrupted"
		}
		return FocusTarget{}, "declined_or_expired: focus was not approved"
	}
	if status := s.waitForInput(ctx); status != "" {
		return FocusTarget{}, status
	}
	for {
		if s.Visible(ctx) != target {
			return FocusTarget{}, focusChanged
		}
		held, err := inputgate.BeforeDispatch(ctx)
		if err != nil || ctx.Err() != nil || session.Err() != nil {
			return FocusTarget{}, "interrupted"
		}
		if !held {
			break
		}
	}
	s.mu.Lock()
	current := s.ctx == session && s.sharingLease() == lease
	s.mu.Unlock()
	if !current || s.InputChanged() || s.revision() != epoch || !s.Activate(ctx, target) {
		return FocusTarget{}, focusChanged
	}
	return target, ""
}
