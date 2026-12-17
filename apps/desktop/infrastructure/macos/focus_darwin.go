package macos

/*
#include <stdlib.h>
#include <stdint.h>
char *orb_visible_target(void);
int orb_activate_target(const char *raw, unsigned long long generation, uintptr_t call);
*/
import "C"

import (
	"context"
	"encoding/json"
	"runtime/cgo"
	"time"
	"unsafe"

	"orb.local/desktop/infrastructure/computer"
)

// Accessibility queries can block while the user interrupts by voice.
// The synchronous native call borrows the handle until it returns.
//
//export orb_dispatch_cancelled
func orb_dispatch_cancelled(call C.uintptr_t) C.int {
	if cgo.Handle(call).Value().(context.Context).Err() != nil {
		return 1
	}
	return 0
}

// VisibleTarget identifies the top document on the captured display. It can
// propose another app only when the active one has no visible document.
func VisibleTarget(ctx context.Context) computer.FocusTarget {
	var target computer.FocusTarget
	if ctx.Err() != nil || !AccessibilityGranted() || !ScreenRecordingGranted() {
		return target
	}
	raw := C.orb_visible_target()
	if raw == nil {
		return target
	}
	defer C.free(unsafe.Pointer(raw))
	if json.Unmarshal([]byte(C.GoString(raw)), &target) != nil {
		return computer.FocusTarget{}
	}
	return target
}

func ActivateTarget(ctx context.Context, target computer.FocusTarget) bool {
	if ctx.Err() != nil || target.ID == 0 || !AccessibilityGranted() || !ScreenRecordingGranted() {
		return false
	}
	data, err := json.Marshal(target)
	if err != nil {
		return false
	}
	raw := C.CString(string(data))
	defer C.free(unsafe.Pointer(raw))
	generation := InputGeneration()
	call := cgo.NewHandle(ctx)
	defer call.Delete()
	if C.orb_activate_target(raw, C.ulonglong(generation), C.uintptr_t(call)) == 0 {
		return false
	}
	// Activation is asynchronous. Never raise a window twice to win a race.
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil && InputGeneration() == generation {
		if FrontMatches(ctx, computer.Window{ID: target.ID}) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-ticker.C:
		}
	}
	return false
}
