package macos

/*
#include <stdlib.h>
#include "display.h"
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/cgo"
	"unsafe"

	"orb.local/core/ink"
	"orb.local/desktop/infrastructure/computer"
)

var errDisplayExpired = errors.New("display drawing expired")

// RegisterDisplayPill keeps the existing voice and control panel accessible
// above display ink. The MyGo window owns its native handle.
func RegisterDisplayPill(handle uintptr) { C.orb_register_display_pill(C.uintptr_t(handle)) }

// CanvasDisplay reads only the primary display geometry in logical points.
// It requires neither a foreground application nor a screenshot.
func CanvasDisplay(ctx context.Context) (computer.Display, error) {
	if err := ctx.Err(); err != nil {
		return computer.Display{}, err
	}
	d := C.orb_canvas_display()
	if d.display == 0 || d.width <= 0 || d.height <= 0 {
		return computer.Display{}, errors.New("primary display unavailable")
	}
	return computer.Display{ID: uint32(d.display), X: int(d.x), Y: int(d.y), W: int(d.width), H: int(d.height)}, ctx.Err()
}

// DisplayInkRevision is independent of marks attached to a single window.
func DisplayInkRevision() uint64 { return uint64(C.orb_display_ink_revision()) }

// ClearDisplayInk synchronously dismisses the canvas and retires queued draws.
func ClearDisplayInk() { C.orb_clear_display_ink() }

// PaintDisplay publishes one immutable scene to the display it was planned on.
// A successful draw pass does not establish that the compositor showed it.
func PaintDisplay(ctx context.Context, d computer.Display, scene ink.Scene, epoch uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := CanvasDisplay(ctx)
	if err != nil {
		return fmt.Errorf("resolve canvas: %w", err)
	}
	if d != current || DisplayInkRevision() != epoch || EscapeStop() {
		return errDisplayExpired
	}
	data, err := json.Marshal(scene)
	if err != nil {
		return fmt.Errorf("encode display drawing: %w", err)
	}
	raw := C.CString(string(data))
	defer C.free(unsafe.Pointer(raw))
	call := cgo.NewHandle(ctx)
	defer call.Delete()
	native := C.orb_display{display: C.uint32_t(d.ID), x: C.int(d.X), y: C.int(d.Y), width: C.int(d.W), height: C.int(d.H)}
	if C.orb_paint_display(native, raw, C.ulonglong(epoch), C.uintptr_t(call)) == 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return errors.New("display drawing interrupted")
	}
	return nil
}

func DisplaySurfaces(ctx context.Context, named bool) ([]computer.DisplaySurface, error) {
	if ctx.Err() != nil || !ScreenRecordingGranted() {
		return nil, errors.New("display inspection unavailable")
	}
	var names C.int
	if named {
		names = 1
	}
	raw := C.orb_display_surfaces(names)
	if raw == nil {
		return nil, errors.New("display window list unavailable")
	}
	defer C.free(unsafe.Pointer(raw))
	var out []computer.DisplaySurface
	if err := json.Unmarshal([]byte(C.GoString(raw)), &out); err != nil {
		return nil, fmt.Errorf("read display geometry: %w", err)
	}
	return out, ctx.Err()
}
