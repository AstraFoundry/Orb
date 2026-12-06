//go:build !darwin

package hearing

import (
	"context"
	"errors"

	"orb.local/core/application"
)

// Ear is the macOS hearing engine. This build cannot load sherpa.
type Ear struct{}

// New returns an ear that reports the models unavailable.
func New() *Ear { return &Ear{} }

// Check reports that recognition is macOS-only in this build.
func (e *Ear) Check() application.Dependency {
	return application.Dependency{
		State:    application.Unavailable,
		Detail:   "Speech recognition models are not installed.",
		Progress: -1,
	}
}

// Open reports that recognition is macOS-only in this build.
func (e *Ear) Open(context.Context, application.Language) (application.HearingStream, error) {
	return nil, errors.New("Speech recognition models are not installed.")
}

// Warm reports that recognition is macOS-only in this build.
func (e *Ear) Warm(context.Context) error {
	return errors.New("Speech recognition models are not installed.")
}

// Close is a no-op.
func (e *Ear) Close() {}

var (
	_ application.Hearing = (*Ear)(nil)
	_ application.Warmer  = (*Ear)(nil)
)
