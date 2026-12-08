//go:build !darwin

package macos

// SettingsWindow is where System Settings shows; never anywhere off macOS.
type SettingsWindow struct {
	Running, Visible, Frontmost bool
	X, Y, Width, Height         int
}

// FindSettingsWindow finds nothing off macOS.
func FindSettingsWindow() SettingsWindow { return SettingsWindow{} }

// AppBundle is empty off macOS.
func AppBundle() string { return "" }

// MicrophoneGranted is false off macOS.
func MicrophoneGranted() bool { return false }

// ScreenRecordingGranted is false off macOS.
func ScreenRecordingGranted() bool { return false }

// AccessibilityGranted is false off macOS.
func AccessibilityGranted() bool { return false }

// MicStatus is the microphone consent; always undetermined off macOS.
type MicStatus int

const (
	MicNotDetermined MicStatus = iota
	MicRestricted
	MicDenied
	MicAuthorized
)

// MicrophoneStatus is undetermined off macOS.
func MicrophoneStatus() MicStatus { return MicNotDetermined }

// ResponsibleApp is empty off macOS.
func ResponsibleApp() string { return "" }

// AppIcon is nil off macOS.
func AppIcon(string, int) []byte { return nil }
