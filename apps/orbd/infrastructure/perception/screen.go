// Package perception requests screen frames over the authenticated host lease.
package perception

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"

	"orb.local/core/perception"
	"orb.local/core/protocol"
)

const ScreenSnapshot = "screen.snapshot"

var ErrRecordingRequired = errors.New("screen recording permission required")

type Host interface {
	Action(context.Context, string, any) (json.RawMessage, error)
}

type Screen struct{ Host Host }

func (s Screen) Snapshot(ctx context.Context, opts perception.CaptureOptions) ([]byte, error) {
	if s.Host == nil {
		return nil, errors.New("screen capture host is unavailable")
	}
	// Pin the response of this action. The visual analyst may retry inference
	// using these bytes, but must never ask the host for a replacement image.
	raw, err := s.Host.Action(ctx, ScreenSnapshot, protocol.ScreenOptions{MaxHeight: opts.MaxHeight})
	if err != nil {
		return nil, fmt.Errorf("request screen snapshot: %w", err)
	}
	// The host action result is protocol.ScreenSnapshot, the same value
	// bootstrap returns for "screen.snapshot".
	var snapshot protocol.ScreenSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return nil, fmt.Errorf("decode screen snapshot: %w", err)
	}
	if snapshot.Reason == protocol.ScreenRecordingRequired && len(snapshot.Image) == 0 {
		return nil, ErrRecordingRequired
	}
	if len(snapshot.Image) == 0 {
		return nil, errors.New("screen capture returned no image")
	}
	if len(snapshot.Image) > 5<<20 {
		return nil, errors.New("screen snapshot exceeds the size limit")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(snapshot.Image))
	if err != nil {
		return nil, fmt.Errorf("read screen snapshot dimensions: %w", err)
	}
	if format != "jpeg" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16384 || cfg.Height > 16384 ||
		(opts.MaxHeight > 0 && cfg.Height > opts.MaxHeight) {
		return nil, errors.New("invalid screen snapshot dimensions or format")
	}
	return snapshot.Image, nil
}

var _ perception.Screen = Screen{}
