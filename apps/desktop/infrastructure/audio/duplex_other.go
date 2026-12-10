//go:build !darwin

package audio

import (
	"context"
	"errors"

	"orb.local/core/application"
)

// PermissionStatus is the microphone authorization state.
type PermissionStatus int

const (
	PermissionNotDetermined PermissionStatus = 0
	PermissionRestricted    PermissionStatus = 1
	PermissionDenied        PermissionStatus = 2
	PermissionAuthorized    PermissionStatus = 3
)

// Status reports microphone permission. It is unavailable off macOS.
func Status() PermissionStatus { return PermissionDenied }

// RequestPermission reports that capture is macOS-only.
func RequestPermission(context.Context) error {
	return errors.New("The microphone is not available.")
}

// Duplex is the macOS microphone and speaker. Off macOS every call fails plainly.
type Duplex struct{ voiceProcessing bool }

// New returns a duplex that cannot open a device.
func New() *Duplex { return &Duplex{voiceProcessing: true} }

// SetVoiceProcessing records the flag. There is no device to apply it to.
func (d *Duplex) SetVoiceProcessing(on bool) { d.voiceProcessing = on }

// RequestPermission reports that capture is macOS-only.
func (d *Duplex) RequestPermission(ctx context.Context) error { return RequestPermission(ctx) }

// Status reports that capture is macOS-only.
func (d *Duplex) Status() PermissionStatus { return Status() }

// Problem explains that this build has no microphone.
func (d *Duplex) Problem() string { return "The microphone is not available." }

// Start reports that capture is macOS-only.
func (d *Duplex) Start(context.Context, func([]float32)) error {
	return errors.New("The microphone is not available.")
}

// Play drops audio. There is no speaker in this build.
func (d *Duplex) Play([]float32) {}

// SetPlaybackGain records nothing. This build has no speaker.
func (d *Duplex) SetPlaybackGain(float32) {}

// Flush is a no-op.
func (d *Duplex) Flush() {}

// Playing is always false.
func (d *Duplex) Playing() bool { return false }

// Levels returns silence.
func (d *Duplex) Levels() application.Levels { return application.Levels{} }

// Stop is a no-op.
func (d *Duplex) Stop() error { return nil }

var _ application.AudioDuplex = (*Duplex)(nil)
