//go:build darwin

// Package macos holds the host's small macOS reads that the window needs and
// MyGo does not offer: where System Settings shows, the running .app, and
// whether a privacy consent was given.
package macos

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework CoreGraphics -framework AVFoundation -framework ApplicationServices
#include <stdlib.h>
#include "guide.h"
*/
import "C"

import (
	"math"
	"unsafe"
)

// SettingsWindow is where System Settings shows, in global points with a
// top-left origin on the primary display.
type SettingsWindow struct {
	// Running reports a System Settings process.
	Running bool
	// Visible reports an on-screen settings window with the bounds below.
	Visible bool
	// Frontmost reports System Settings as the active application.
	Frontmost           bool
	X, Y, Width, Height int
}

// FindSettingsWindow reads the System Settings window from the window
// server. It is safe to call from any goroutine.
func FindSettingsWindow() SettingsWindow {
	var native C.orb_settings_window
	C.orb_find_settings_window(&native)
	return SettingsWindow{
		Running: native.running == 1, Visible: native.visible == 1, Frontmost: native.frontmost == 1,
		X: int(math.Round(float64(native.x))), Y: int(math.Round(float64(native.y))),
		Width: int(math.Round(float64(native.width))), Height: int(math.Round(float64(native.height))),
	}
}

// AppBundle is the path of the running .app, or "" outside a bundle.
func AppBundle() string {
	buffer := make([]byte, 4096)
	if C.orb_app_bundle((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer))) != 1 {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// MicrophoneGranted reports whether the user allowed the microphone.
func MicrophoneGranted() bool { return C.orb_microphone_granted() == 1 }

// ScreenRecordingGranted reports whether the user allowed screen recording.
func ScreenRecordingGranted() bool { return C.orb_screen_recording_granted() == 1 }

// AccessibilityGranted reports whether Orb is trusted for Accessibility.
func AccessibilityGranted() bool { return C.orb_accessibility_granted() == 1 }

// MicStatus is the microphone consent as macOS keeps it.
type MicStatus int

const (
	MicNotDetermined MicStatus = iota
	MicRestricted
	MicDenied
	MicAuthorized
)

// MicrophoneStatus reads the microphone consent without asking.
func MicrophoneStatus() MicStatus { return MicStatus(C.orb_microphone_status()) }

// ResponsibleApp is the .app privacy lists name for this process: its own
// bundle, or the terminal's or editor's app when it runs outside one; ""
// when there is none.
func ResponsibleApp() string {
	buffer := make([]byte, 4096)
	if C.orb_responsible_app((*C.char)(unsafe.Pointer(&buffer[0])), C.size_t(len(buffer))) != 1 {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

// AppIcon is the Finder icon of the app at path as a px×px PNG, or nil.
func AppIcon(path string, px int) []byte {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var out unsafe.Pointer
	var n C.size_t
	if C.orb_app_icon_png(cpath, C.int(px), &out, &n) != 1 {
		return nil
	}
	defer C.free(out)
	return C.GoBytes(out, C.int(n))
}
