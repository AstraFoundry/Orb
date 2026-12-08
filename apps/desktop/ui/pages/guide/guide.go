// Package guide is the borderless card that floats under System Settings
// while the user gives Orb a privacy consent: what to do in the list above,
// over a tray holding the very entry to look for, Orb's app as the list
// shows it. For lists that take a drop, the tray's app can be dragged there.
package guide

import (
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/assets"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Width is the guide's narrowest; the host widens it to the settings pane.
const Width = 360

// Height sizes the window: the instruction over the tray.
func Height(runtime.GuidePane) int { return 112 }

// pad insets the card's content; the tray's corners follow.
const pad = 10

// Render draws the guide over a transparent window.
func Render(c *ui.Context, store *runtime.Store) {
	t := theme.Apply(c)
	c.Root().Background(ui.Transparent)
	g := store.Guide
	if g.Pane == "" {
		return
	}
	cat := store.Copy()
	text := copy.GuideMicrophone
	switch {
	case draggable(g):
		text = copy.GuideDrag
	case g.Host:
		text = copy.GuideMicrophoneHost
	case g.Pane == runtime.GuideScreenRecording:
		text = copy.GuideScreenRecording
	}
	ui.Column(c.Key(g.Shown)).Fill().Padding(pad).Gap(8).Radius(theme.RadiusCard).
		Background(t.Card).Border(1, t.Border).Transition(kit.Enter).Children(func() {
		ui.Row(c).Height(36).Gap(8).PaddingStart(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.ArrowUp).Size(14, 14).TextColor(t.Text)
			ui.Text(c, cat.Text(text)).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.3).Grow(1).Shrink(1)
			kit.Ghost(c.Key("close"), t, icons.X, cat.Text(copy.Close)).OnClick(func() {
				if store.CloseGuide != nil {
					store.CloseGuide()
				}
			})
		})
		tray(c, t, cat, g)
	})
}

func draggable(g runtime.Guide) bool { return g.Pane.Takes() && len(g.App.Formats()) > 0 }

// tray holds the entry to look for, drawn as the list draws it: the app's
// icon and name. Where the list takes a drop it is the app as a file, to
// drag there; elsewhere it only shows what to look for.
func tray(c *ui.Context, t theme.Tokens, cat copy.Catalog, g runtime.Guide) {
	name := g.Name
	if name == "" {
		name = cat.Text(copy.AppName)
	}
	drag := draggable(g)
	tile := ui.Row(c.Key("app")).Height(48).Padding(0, 12, 0, 8).Gap(10).AlignItems(ui.Center).
		Radius(theme.RadiusCard-pad).Border(1, t.Border).Background(t.Canvas).Label(name)
	if drag {
		tile.Cursor(ui.CursorGrab).DragData(g.App)
		if tile.Hovered() {
			tile.Background(t.FlatFace)
		}
		if tile.Dragging() {
			tile.Opacity(0.48)
		}
	}
	tile.Children(func() {
		var icon ui.ImageSource = g.Icon
		if icon == nil {
			if b := assets.App(); b != nil {
				icon = b
			}
		}
		if icon != nil {
			ui.Image(c, icon).Size(32, 32)
		}
		ui.Text(c, name).FontSize(theme.Body).FontWeight(500).Grow(1).SingleLine().Ellipsis("…")
	})
}
