package voicepill

import (
	"time"

	"orb.local/core/domain"
)

// Float is what the screen-level pill does with the live line.
type Float int

const (
	// FloatHide keeps the screen pill off. The window, when it is in front,
	// owns the line.
	FloatHide Float = iota
	// FloatShow puts the line on the screen pill while Orb hears, thinks or speaks.
	FloatShow
	// FloatHold leaves the screen pill up after the exchange, until the linger ends.
	FloatHold
)

// HUDLinger is how long the screen pill stays after the exchange when Orb
// is not the app in front.
const HUDLinger = 2500 * time.Millisecond

// WindowCaption reports whether the main window draws its own capsule.
// Home keeps the stage captions. Another page draws the capsule only while
// Orb is the app in front and a line is live, so it never sits beside the
// screen pill.
func WindowCaption(path string, phase domain.VoicePhase, inFront bool) bool {
	return inFront && Active(phase) && path != "/" && path != ""
}

// Floating chooses the screen pill. wasLive is true when that pill was up
// for an exchange that has now ended. holding is true while the linger is
// still running. Coming back to Orb hides it at once, even during the linger.
func Floating(live, inFront, wasLive, holding bool) Float {
	if inFront {
		return FloatHide
	}
	if live {
		return FloatShow
	}
	if wasLive || holding {
		return FloatHold
	}
	return FloatHide
}

// InFront reports whether the user is in Orb with a window on screen.
// Keyboard focus is the wrong signal: the goals page is a web view, and the
// screen pill is a panel that does not take activation, so either can hold
// the key window while Orb is still the app the user is in.
func InFront(appActive, mainOnScreen, onboardingOnScreen bool) bool {
	if !appActive {
		return false
	}
	return mainOnScreen || onboardingOnScreen
}
