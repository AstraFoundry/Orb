//go:build !darwin

package macos

import (
	"context"
	"errors"

	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/desktop/infrastructure/computer"
)

func FrontControls(context.Context) (computer.Window, error) {
	return computer.Window{}, errors.New("Mac required")
}
func BackgroundControls(ctx context.Context) (computer.Window, error) { return FrontControls(ctx) }
func FrontMatches(context.Context, computer.Window) bool              { return false }
func InputActivity() computer.InputActivity                           { return computer.InputActivity{Held: true} }
func ForegroundApp() string                                           { return "" }
func WatchInput(bool)                                                 {}
func VoiceShortcut() bool                                             { return false }
func EscapeStop() bool                                                { return false }
func InputGeneration() uint64                                         { return 0 }

func EraseMarks() {}
func Annotate(context.Context, computer.Window, protocol.ComputerStep) error {
	return errors.New("Mac required")
}

func SelectText(context.Context, computer.Window, computer.Item, string) error {
	return errors.New("Mac required")
}

func OverlayRevision() uint64 { return 0 }
func InvalidateInk()          {}
func Paint(context.Context, computer.Window, ink.Scene, uint64) error {
	return errors.New("Mac required")
}

func CanvasDisplay(context.Context) (computer.Display, error) {
	return computer.Display{}, errors.New("Mac required")
}
func DisplayInkRevision() uint64  { return 0 }
func RegisterDisplayPill(uintptr) {}
func ClearDisplayInk()            {}
func PaintDisplay(context.Context, computer.Display, ink.Scene, uint64) error {
	return errors.New("Mac required")
}

func WindowJPEG(ctx context.Context, w computer.Window) ([]byte, error) {
	return computer.WindowJPEG(ctx, w)
}

func VisibleTarget(context.Context) computer.FocusTarget        { return computer.FocusTarget{} }
func ActivateTarget(context.Context, computer.FocusTarget) bool { return false }

func PressButton(context.Context, computer.Window, computer.Item) error {
	return errors.New("Mac required")
}

func DisplaySurfaces(context.Context, bool) ([]computer.DisplaySurface, error) {
	return nil, errors.New("Mac required")
}

func ResolveApp(context.Context, string) computer.AppTarget    { return computer.AppTarget{} }
func OpenApp(context.Context, computer.AppTarget, uint64) bool { return false }
