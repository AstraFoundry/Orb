package computer

import (
	"context"
	"errors"
	"time"
)

// ErrWindowPending is limited to transient AX readiness. Access denial,
// protected content and an unknown owner must never cause a retry.
var ErrWindowPending = errors.New("foreground window is not ready")

// ErrUnexpectedApp reports a foreground switch inside a native read.
var ErrUnexpectedApp = errors.New("foreground application changed")

type expectedAppKey struct{}

// ExpectedApp lets the native reader check the same owner it will query,
// closing the gap between a foreground poll and the first AX request.
func ExpectedApp(ctx context.Context) string {
	app, _ := ctx.Value(expectedAppKey{}).(string)
	return app
}

// A launch receipt proves activation only. Follow Skydive's separation of
// stale observations from dispatch. Here the local evidence is an AX tree,
// so wait for a fresh read without activating an app or replaying an input.
func (s *Session) readExpected(ctx context.Context, app string, input, epoch uint64) (Window, Result) {
	ctx = context.WithValue(ctx, expectedAppKey{}, app)
	check := func() Result {
		switch {
		case ctx.Err() != nil:
			return Result{Status: "interrupted"}
		case input != s.inputGeneration() || s.InputChanged():
			return Result{Diagnostic: "manual_input", Status: "manual_input: stop"}
		case epoch != s.revision():
			return Result{Diagnostic: "display_changed", Status: focusChanged}
		}
		if s.ForegroundApp != nil {
			if owner := s.ForegroundApp(); owner == "" {
				return Result{Diagnostic: "read_failed", Status: "window_not_ready: no foreground owner"}
			} else if owner != app {
				return unexpectedApp()
			}
		}
		return Result{}
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for delay := 40 * time.Millisecond; ; delay = min(2*delay, 240*time.Millisecond) {
		if failed := check(); failed.Status != "" {
			return Window{}, failed
		}
		w, err := s.Driver.Read(ctx)
		if failed := check(); failed.Status != "" {
			return Window{}, failed
		}
		if errors.Is(err, ErrUnexpectedApp) || w.App != "" && w.App != app {
			return Window{}, unexpectedApp()
		}
		if err == nil && w.App == app && w.ID != 0 && len(w.Items) > 0 {
			return w, Result{}
		}
		pending := errors.Is(err, ErrWindowPending) || (err == nil && w.App == app && !w.NoPreview)
		if !pending || s.ForegroundApp == nil {
			return Window{}, Result{Diagnostic: "read_failed", Status: "no_accessible_window: could not read the expected window"}
		}
		if time.Until(deadline) < delay {
			return Window{}, Result{Diagnostic: "window_pending", Status: "window_not_ready: no input sent"}
		}
		select {
		case <-ctx.Done():
			return Window{}, Result{Status: "interrupted"}
		case <-time.After(delay):
		}
	}
}

func unexpectedApp() Result {
	return Result{Diagnostic: "unexpected_app", Status: "unexpected_app: stop"}
}

func canRefresh(op string, before Window) bool {
	return op != "observe" && !Annotation(op) && op != "snapshot" && op != "record" &&
		!before.NoPreview && !before.Dialog && before.ID != 0 && before.App != ""
}

// A new observation can replace a stale control tree, never an approval.
// Only the pre-dispatch path can issue this receipt. Session.Step has already
// retired the old frame. Keep unrelated windows, dialogs and captures out.
func (s *Session) staleControls(op string, before, after Window, epoch, lease uint64) bool {
	if !canRefresh(op, before) || pointerAction(op) && s.approvedPointer.Load() != s.pointerGeneration() {
		return false
	}
	if !sameSurface(before, after) || s.InputChanged() || s.revision() != epoch {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sharingLease() == lease
}

func skippedStep(w Window, reason string) Result {
	return Result{App: w.App, Surface: w.ID, Diagnostic: reason, Status: "stale_context: input skipped. Observe again and verify prior effects before deciding what remains."}
}
