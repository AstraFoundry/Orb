// Package hud is the floating voice pill: while Orb hears or speaks and its
// window is not in front, a small dark capsule near the bottom of the screen
// shows the Orb and the live line, so the user can talk to it from any app.
package hud

import (
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/voicepill"
)

// Window geometry.
const (
	Width  = 600
	Height = 96
)

// Page is the pill window's state.
type Page struct {
	Store *runtime.Store
	// Open brings the main window forward when the caption is clicked.
	Open func()
}

// View builds the pill window.
func (p *Page) View(c *ui.Context) {
	theme.Apply(c)
	c.Root().Background(ui.Transparent)
	ui.Column(c).Fill().Background(ui.Transparent).AlignItems(ui.Center).Justify(ui.End).Padding(0, 0, 14, 0).Children(func() {
		voicepill.Render(c, p.Store, Width-24, true, p.Open)
	})
}
