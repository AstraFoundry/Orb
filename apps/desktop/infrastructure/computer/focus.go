package computer

import (
	"context"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"orb.local/core/inputgate"
	"orb.local/core/protocol"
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
	ctx, cancel := s.WithControl(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	session := s.current()
	if session == nil || s.Visible == nil {
		data, err := capture()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return data, err
	}
	before := s.Visible(ctx)
	data, err := capture()
	after := s.Visible(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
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
func (s *Session) focusForObservation(ctx, session context.Context, epoch, lease uint64, prime bool, clock *stepClock) (FocusTarget, string) {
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
	status := s.reviewFocus(ctx, session, epoch, lease, review, clock, func() bool { return s.Visible(ctx) == target })
	if status != "" {
		return FocusTarget{}, status
	}
	clock.DispatchUS = clock.offset()
	if !s.Activate(ctx, target) {
		return FocusTarget{}, focusChanged
	}
	return target, ""
}

// AppTarget is resolved locally. A model cannot supply an executable path,
// bundle identifier, command line, URL or prior window handle.
type AppTarget struct {
	Name, Bundle, Path string
	Front              int
}

func (s *Session) openApp(ctx, session context.Context, epoch, lease uint64, name, scope string, clock *stepClock) Result {
	if s.ResolveApp == nil || s.OpenApp == nil || name == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 100 || strings.ContainsAny(name, "/:\\") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return Result{Status: "app_not_found"}
	}
	s.mu.Lock()
	if s.ctx == session {
		s.screen = screenTarget{}
		s.edit = editLocation{}
		s.pointed = Item{}
		s.last = time.Now()
	}
	s.mu.Unlock()
	// Record the pre-launch input generation before resolution. Automatic
	// approval must never clear a takeover during the lookup or review.
	s.approvedInput.Store(s.inputGeneration())
	target := s.ResolveApp(ctx, name)
	if target.Bundle == "" || target.Name == "" || target.Path == "" {
		return Result{Status: "app_not_found"}
	}
	if target.Front <= 0 {
		return Result{Status: focusChanged}
	}
	review := Review{Op: "open_app", Navigation: true, App: target.Name, Detail: target.Path,
		Browse: scope != "" && protocol.BrowserApp(target.Bundle), Scope: scope, Bundle: target.Bundle}
	if status := s.reviewFocus(ctx, session, epoch, lease, review, clock, func() bool { return s.ResolveApp(ctx, name) == target }); status != "" {
		return Result{Status: status}
	}
	clock.DispatchUS = clock.offset()
	if !s.OpenApp(ctx, target, s.approvedInput.Load()) || ctx.Err() != nil || session.Err() != nil || s.InputChanged() {
		return Result{Status: "app_unverified"}
	}
	return Result{Status: "app_frontmost", App: target.Bundle}
}

func (s *Session) reviewFocus(ctx, session context.Context, epoch, lease uint64, review Review, clock *stepClock, valid func() bool) string {
	if !s.requestReview(ctx, session, review, clock) {
		if ctx.Err() != nil || session.Err() != nil {
			return "interrupted"
		}
		return "declined_or_expired: focus was not approved"
	}
	defer s.endActivity()
	if status := s.guardActivity(ctx, review.Op); status != "" {
		return status
	}
	if status := s.waitForInput(ctx); status != "" {
		return status
	}
	for {
		if !valid() {
			return focusChanged
		}
		held, err := inputgate.BeforeDispatch(ctx)
		if err != nil || ctx.Err() != nil || session.Err() != nil {
			return "interrupted"
		}
		if !held {
			break
		}
	}
	s.mu.Lock()
	current := s.ctx == session && s.sharingLease() == lease
	s.mu.Unlock()
	if !current || s.InputChanged() || s.revision() != epoch {
		return focusChanged
	}
	return ""
}
