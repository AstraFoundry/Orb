package macos

import (
	"context"
	"errors"
	"testing"

	"orb.local/core/ink"
	"orb.local/desktop/infrastructure/computer"
)

// These tests never submit a valid drawing or request screen access.
func TestCancelledDisplayInk(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := CanvasDisplay(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("read after cancellation: %v", err)
	}
	if err := PaintDisplay(ctx, computer.Display{}, ink.Scene{}, DisplayInkRevision()); !errors.Is(err, context.Canceled) {
		t.Fatalf("paint after cancellation: %v", err)
	}
}

func TestDisplayInkRejectsChangedSurface(t *testing.T) {
	d, err := CanvasDisplay(t.Context())
	if err != nil {
		t.Skip("no active primary display")
	}
	if d.ID == 0 || d.W <= 0 || d.H <= 0 {
		t.Fatalf("invalid display: %+v", d)
	}
	epoch := DisplayInkRevision()
	for name, change := range map[string]func(*computer.Display){
		"display": func(d *computer.Display) { d.ID = 0 },
		"x":       func(d *computer.Display) { d.X++ },
		"y":       func(d *computer.Display) { d.Y++ },
		"width":   func(d *computer.Display) { d.W++ },
		"height":  func(d *computer.Display) { d.H++ },
	} {
		stale := d
		change(&stale)
		if err := PaintDisplay(t.Context(), stale, ink.Scene{}, epoch); !errors.Is(err, errDisplayExpired) {
			t.Errorf("changed %s: expected display expiry, got %v", name, err)
		}
	}
}

func TestDisplayInkOwnsItsRevision(t *testing.T) {
	display, window := DisplayInkRevision(), OverlayRevision()
	ClearDisplayInk()
	if DisplayInkRevision() == display || OverlayRevision() != window {
		t.Fatal("display clear must retire only display updates")
	}
	if d, err := CanvasDisplay(t.Context()); err == nil {
		if err := PaintDisplay(t.Context(), d, ink.Scene{}, display); !errors.Is(err, errDisplayExpired) {
			t.Fatalf("stale revision after clear: %v", err)
		}
	}
}
