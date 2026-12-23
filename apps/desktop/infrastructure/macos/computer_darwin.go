package macos

/*
#cgo LDFLAGS: -framework ScreenCaptureKit -framework Carbon
#include <stdlib.h>
#include <stdint.h>
void *orb_clean_jpeg(unsigned int window, int *length);
unsigned long long orb_overlay_revision(void);
void orb_invalidate_ink(void);
int orb_draw_mark(const char *raw);
int orb_select_text(const char *raw);
int orb_press_button(const char *raw, unsigned long long expected, unsigned long long pointer, uintptr_t call);
void orb_erase_marks(void);
char *orb_front_controls(int *own, int *pending, int passive, const char *expected, int *mismatch);
char *orb_foreground_app(void);
int orb_input_activity(unsigned long long *out);
int orb_front_matches(unsigned int expected);
void orb_watch_input(int enabled);
int orb_voice_shortcut(void);
int orb_escape_stop(void);
unsigned long long orb_input_generation(void);
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/cgo"
	"time"
	"unsafe"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

// FrontControls reads the front window in global logical points. The user
// must already have granted both permissions. Never prompt from a tool call.
func FrontControls(ctx context.Context) (computer.Window, error) {
	return frontControls(ctx, 0)
}

func BackgroundControls(ctx context.Context) (computer.Window, error) {
	return frontControls(ctx, 1)
}

func frontControls(ctx context.Context, passive C.int) (computer.Window, error) {
	var w computer.Window
	if ctx.Err() != nil || !ScreenRecordingGranted() || !AccessibilityGranted() {
		return w, errors.New("computer access unavailable")
	}
	var own, pending, mismatch C.int
	var expected *C.char
	if app := computer.ExpectedApp(ctx); app != "" {
		expected = C.CString(app)
		defer C.free(unsafe.Pointer(expected))
	}
	raw := C.orb_front_controls(&own, &pending, passive, expected, &mismatch)
	if raw == nil {
		if mismatch != 0 {
			return w, computer.ErrUnexpectedApp
		}
		if own != 0 {
			return w, computer.ErrOwnWindow
		}
		if pending != 0 {
			return w, computer.ErrWindowPending
		}
		return w, errors.New("no accessible foreground window")
	}
	defer C.free(unsafe.Pointer(raw))
	w, err := decodeFrontControls([]byte(C.GoString(raw)))
	if err != nil {
		return computer.Window{}, err
	}
	return w, ctx.Err()
}

func decodeFrontControls(raw []byte) (computer.Window, error) {
	var frame struct {
		computer.Window
		Items []struct {
			computer.Item
			Destination string
			CaretLine   *string
		}
	}
	if err := json.Unmarshal(raw, &frame); err != nil {
		return computer.Window{}, fmt.Errorf("decode controls: %w", err)
	}
	w := frame.Window
	w.Items = make([]computer.Item, 0, len(frame.Items))
	for _, control := range frame.Items {
		it := control.Item
		it.KeyboardInput = false
		if control.CaretLine != nil && !w.Dialog && !w.NoPreview {
			it.BindKeyboard(*control.CaretLine)
		}
		if protocol.BrowserApp(w.App) && it.Role == "AXLink" {
			it.LinkURL = control.Destination
		}
		w.Items = append(w.Items, it)
	}
	return w, nil
}

func FrontMatches(ctx context.Context, w computer.Window) bool {
	return ctx.Err() == nil && ScreenRecordingGranted() && AccessibilityGranted() && C.orb_front_matches(C.uint(w.ID)) != 0
}

func ForegroundApp() string {
	raw := C.orb_foreground_app()
	if raw == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(raw))
	return C.GoString(raw)
}

func InputActivity() computer.InputActivity {
	var values [4]C.ulonglong
	held := C.orb_input_activity(&values[0]) != 0
	return computer.InputActivity{
		Pointer: time.Duration(values[0]), Keyboard: time.Duration(values[1]),
		Click: time.Duration(values[2]), Now: time.Duration(values[3]), Held: held,
	}
}

func WatchInput(on bool) {
	if on {
		C.orb_watch_input(1)
	} else {
		C.orb_watch_input(0)
	}
}

func VoiceShortcut() bool     { return C.orb_voice_shortcut() != 0 }
func EscapeStop() bool        { return C.orb_escape_stop() != 0 }
func InputGeneration() uint64 { return uint64(C.orb_input_generation()) }

func EraseMarks() { C.orb_erase_marks() }
func Annotate(ctx context.Context, w computer.Window, p protocol.ComputerStep) error {
	var it computer.Item
	if p.Target > 0 && p.Target <= len(w.Items) {
		it = w.Items[p.Target-1]
	} else if p.Op != "clear" {
		return errors.New("annotation target unavailable")
	}
	data, err := json.Marshal(map[string]any{
		"app": w.App, "id": w.ID, "window": []int{w.X, w.Y, w.W, w.H},
		"op": p.Op, "x": it.X, "y": it.Y, "w": it.W, "h": it.H,
		"color": p.Color, "background": p.Background, "text": p.Text,
	})
	if err != nil {
		return err
	}
	raw := C.CString(string(data))
	defer C.free(unsafe.Pointer(raw))
	if ctx.Err() != nil || C.orb_draw_mark(raw) == 0 {
		return errors.New("annotation cancelled")
	}
	return nil
}

func SelectText(ctx context.Context, w computer.Window, it computer.Item, old string) error {
	if !FrontMatches(ctx, w) || EscapeStop() || !it.Focused || !it.RangeEditable || it.ReadOnly || it.Truncated {
		return errors.New("text selection unavailable")
	}
	payload, err := json.Marshal(map[string]any{"app": w.App, "title": w.Title, "id": w.ID, "x": it.X, "y": it.Y, "w": it.W, "h": it.H, "value": it.Value, "old": old})
	if err != nil {
		return fmt.Errorf("encode selection: %w", err)
	}
	raw := C.CString(string(payload))
	defer C.free(unsafe.Pointer(raw))
	if ctx.Err() != nil || C.orb_select_text(raw) == 0 || !FrontMatches(ctx, w) || EscapeStop() {
		return errors.New("cannot verify selection")
	}
	return nil
}

func OverlayRevision() uint64 { return uint64(C.orb_overlay_revision()) }
func InvalidateInk()          { C.orb_invalidate_ink() }

func Paint(ctx context.Context, w computer.Window, scene ink.Scene, epoch uint64) error {
	data, err := json.Marshal(map[string]any{
		"op": "ink", "app": w.App, "id": w.ID, "window": []int{w.X, w.Y, w.W, w.H},
		"epoch": epoch, "scene": scene,
	})
	if err != nil {
		return fmt.Errorf("encode overlay: %w", err)
	}
	raw := C.CString(string(data))
	defer C.free(unsafe.Pointer(raw))
	if ctx.Err() != nil || C.orb_draw_mark(raw) == 0 {
		return errors.New("drawing interrupted")
	}
	return nil
}

// WindowJPEG uses a single-window ScreenCaptureKit filter. The overlay and
// review controls are separate windows even when they overlap the target.
func WindowJPEG(ctx context.Context, w computer.Window) ([]byte, error) {
	if w.ID == 0 || w.NoPreview || !FrontMatches(ctx, w) {
		return nil, errors.New("window unavailable")
	}
	var length C.int
	data := C.orb_clean_jpeg(C.uint(w.ID), &length)
	if data == nil {
		return nil, errors.New("window capture unavailable")
	}
	defer C.free(data)
	if length <= 0 || length > 2<<20 || !FrontMatches(ctx, w) {
		return nil, errors.New("window changed")
	}
	return C.GoBytes(data, length), nil
}

// PressButton resolves the reviewed visible control one final time on the Mac.
// Only the following observation can establish the effect of the press.
func PressButton(ctx context.Context, w computer.Window, it computer.Item) error {
	generation := InputGeneration()
	pointer := InputActivity().Pointer
	pane := w.App == "com.apple.systempreferences" && (it.Role == "AXRow" && it.Sidebar || it.Role == "AXMenuItem" && !it.Sidebar) && it.NativeSelect && !it.Selected && !w.Dialog && !w.NoPreview
	link := protocol.BrowserApp(w.App) && it.BrowsableLink() && !w.Dialog && !w.NoPreview
	if ctx.Err() != nil || EscapeStop() || (!pane && !link && !it.Searchable(w) && it.Role != "AXButton") || it.VisualOnly || !AccessibilityGranted() || !ScreenRecordingGranted() {
		return errors.New("button unavailable")
	}
	payload, err := json.Marshal(map[string]any{"app": w.App, "id": w.ID, "title": w.Title, "item": it, "url": it.LinkURL})
	if err != nil {
		return fmt.Errorf("encode button: %w", err)
	}
	raw := C.CString(string(payload))
	defer C.free(unsafe.Pointer(raw))
	call := cgo.NewHandle(ctx)
	defer call.Delete()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	result := C.orb_press_button(raw, C.ulonglong(generation), C.ulonglong(pointer), C.uintptr_t(call))
	if result == 0 && (link || it.Searchable(w)) {
		return computer.ErrTargetChanged
	}
	if result != 1 {
		return errors.New("button press unconfirmed")
	}
	return nil
}
