//go:build !darwin

package speech

import (
	"context"
	"errors"

	"orb.local/core/application"
)

// Speaker is the macOS speech engine.
type Speaker struct{}

// New returns a speaker that cannot synthesize on this OS.
func New() *Speaker { return &Speaker{} }

// Check reports that synthesis is unavailable.
func (s *Speaker) Check() application.Dependency {
	return application.Dependency{State: application.Unavailable, Detail: "No speech model is installed.", Progress: -1}
}

// Speak reports that synthesis is macOS-only in this build.
func (s *Speaker) Speak(context.Context, string, application.Language, string) (<-chan []float32, error) {
	return nil, errors.New("No speech model is installed.")
}

// Warm reports that synthesis is macOS-only in this build.
func (s *Speaker) Warm(context.Context) error {
	return errors.New("No speech model is installed.")
}

// Close is a no-op.
func (s *Speaker) Close() {}

var (
	_ application.Speech = (*Speaker)(nil)
	_ application.Warmer = (*Speaker)(nil)
)
