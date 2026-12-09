// Package qt is the QTA assertion helper. Every check names what failed.
package qt

import (
	"errors"

	"orb.local/qta/internal/trace"
)

// A Reporter receives a failed check. *testing.T implements it.
type Reporter interface {
	Helper()
	Errorf(format string, args ...any)
}

// Step marks the step the following checks belong to.
func Step(t Reporter, name string) {
	t.Helper()
	trace.Step(t, name)
}

// Equal fails when got and want differ. The message carries what and the current step.
func Equal[T comparable](t Reporter, what string, got, want T) {
	t.Helper()
	if got == want {
		return
	}
	t.Errorf("%s: step %s: got %#v, want %#v", what, trace.Current(t), got, want)
}

// True fails when ok is false.
func True(t Reporter, what string, ok bool) {
	t.Helper()
	if ok {
		return
	}
	t.Errorf("%s: step %s", what, trace.Current(t))
}

// NoError fails when err is non-nil.
func NoError(t Reporter, what string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	t.Errorf("%s: step %s: got %s", what, trace.Current(t), err.Error())
}

// ErrorIs fails when err is not target.
func ErrorIs(t Reporter, what string, err, target error) {
	t.Helper()
	if errors.Is(err, target) {
		return
	}
	got := "<nil>"
	if err != nil {
		got = err.Error()
	}
	t.Errorf("%s: step %s: got %s", what, trace.Current(t), got)
}
