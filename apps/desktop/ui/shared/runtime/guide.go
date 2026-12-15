package runtime

import (
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// GuidePane is a System Settings privacy list the user puts Orb on by hand.
type GuidePane string

const (
	GuideMicrophone      GuidePane = "microphone"
	GuideScreenRecording GuidePane = "screen-recording"
	GuideAccessibility   GuidePane = "accessibility"
)

// Takes reports whether the pane's list takes an app dropped on it; the
// microphone list only lists apps that asked, to be switched on.
func (p GuidePane) Takes() bool { return p == GuideAccessibility || p == GuideScreenRecording }

// Guide is the card that floats under System Settings while the user gives
// Orb a privacy consent. Main thread.
type Guide struct {
	// Pane is the list guided; empty while no guide is open.
	Pane GuidePane
	// App is Orb's .app as file data, for the lists that take a drop.
	App transfer.Data
	// Name and Icon are the entry to look for in the list, as the list
	// shows it ("Orb.app"). Host is set when Orb runs outside its own .app
	// (go run from a terminal): macOS then lists the app it runs from.
	Name string
	Icon ui.ImageSource
	Host bool
	// Shown counts the times the guide appeared, so it enters each time.
	Shown int
	// Step and Total apply only to the linked computer permissions.
	Step, Total        int
	Dragging, Fallback bool
	// Drag reports a native drag starting or ending on the main thread.
	Drag func(active, dropped bool)
}

// ComputerAccess is read locally, independently of the agent approval policy.
type ComputerAccess struct {
	ScreenRecording, Accessibility bool
	// Unbundled builds have no Orb.app to drag. Never offer a terminal's
	// or editor's bundle for computer control.
	Unbundled bool
}

// GuideComputer opens just the missing permissions, in the order used by
// Grok Bot's drag guide. It is a request, never a System Settings pane.
const GuideComputer GuidePane = "computer"

// Missing returns the panes to visit. An unbundled host cannot identify
// computer access for Orb itself.
func (a ComputerAccess) Missing() []GuidePane {
	if a.Unbundled {
		return nil
	}
	var missing []GuidePane
	if !a.Accessibility {
		missing = append(missing, GuideAccessibility)
	}
	if !a.ScreenRecording {
		missing = append(missing, GuideScreenRecording)
	}
	return missing
}
