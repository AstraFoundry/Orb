package kit

import (
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
)

// hintDelay is how long ⌘ must be held before shortcut hints show, so a
// quick ⌘C never flashes them.
const hintDelay = 300 * time.Millisecond

// cmdSince is when ⌘ went down; views build on the main thread, so one
// value serves every caller in a frame.
var cmdSince time.Time

// Hints reports whether shortcut hints show: ⌘ alone held for a moment,
// in this window, or in the feed's web shell when shell says so. It asks
// for the frame that crosses the delay.
func Hints(c *ui.Context, shell bool) bool {
	if c.Modifiers() != ui.Cmd && !shell {
		cmdSince = time.Time{}
		return false
	}
	now := c.Now()
	if cmdSince.IsZero() {
		cmdSince = now
	}
	if wait := hintDelay - now.Sub(cmdSince); wait > 0 {
		c.After(wait)
		return false
	}
	return true
}

// Keys is a shortcut hint, one Sunbeam keycap per key, fading in place.
func Keys(c *ui.Context, keys ...string) ui.Element {
	return sunbeam.Keys(c, keys...).Transition(Enter)
}
