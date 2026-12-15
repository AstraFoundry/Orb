// Package guide is the borderless card that floats under System Settings
// while the user gives Orb a privacy consent: what to do in the list above,
// over a tray holding the very entry to look for, Orb's app as the list
// shows it. For lists that take a drop, the tray's app can be dragged there.
package guide

import (
	"github.com/egoist/mygo/transfer"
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

// Height includes the application tile that sits halfway over the top of the 100-point card.
func Height(pane runtime.GuidePane) int {
	if pane.Takes() {
		return 124
	}
	return 112
}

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
	if g.Pane.Takes() {
		dragCard(c, t, store)
		return
	}
	text := copy.GuideMicrophone
	if g.Host {
		text = copy.GuideMicrophoneHost
	}
	ui.Column(c.Key(g.Shown)).Fill().Padding(pad).Gap(8).Radius(theme.RadiusCard).
		Background(t.Card).Border(1, t.Border).Transition(kit.Enter).Children(func() {
		ui.Row(c).Height(36).Gap(8).PaddingStart(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.ArrowUp).Size(14, 14).TextColor(t.Text)
			ui.Text(c, cat.Text(text)).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.3).Grow(1).Shrink(1)
			closeButton(c, t, store)
		})
		tray(c, t, cat, g)
	})
}

func closeButton(c *ui.Context, t theme.Tokens, store *runtime.Store) ui.Element {
	return kit.Ghost(c.Key("close"), t, icons.X, store.Copy().Text(copy.Close)).OnClick(func() {
		if store.CloseGuide != nil {
			store.CloseGuide()
		}
	})
}

func icon(g runtime.Guide) ui.ImageSource {
	if g.Icon != nil {
		return g.Icon
	}
	return assets.App()
}

// The microphone list cannot accept a drop.
func tray(c *ui.Context, t theme.Tokens, cat copy.Catalog, g runtime.Guide) {
	name := g.Name
	if name == "" {
		name = cat.Text(copy.AppName)
	}
	ui.Row(c.Key("app")).Height(48).Padding(0, 12, 0, 8).Gap(10).AlignItems(ui.Center).
		Radius(theme.RadiusCard-pad).Border(1, t.Border).Background(t.Canvas).Label(name).Children(func() {
		ui.Image(c, icon(g)).Size(32, 32)
		ui.Text(c, name).FontSize(theme.Body).FontWeight(500).Grow(1).SingleLine().Ellipsis("…")
	})
}

// Grok Bot 1.11.1's PermissionDragGuideCardView puts a 48-point tile
// across the panel edge, then centered instructions and two step dots.
// Keep the geometry but use Orb's own artwork and Sunbeam materials.
func dragCard(c *ui.Context, t theme.Tokens, store *runtime.Store) {
	g, cat := store.Guide, store.Copy()
	title, detail := instructions(cat, g)
	ui.Column(c.Key(g.Shown)).Fill().AlignItems(ui.Center).Transition(kit.Enter).Children(func() {
		ui.Column(c).Margin(24, 0, 0, 0).FillWidth().Height(100).Padding(34, 0, 0, 0).AlignItems(ui.Center).Radius(22).
			Gradient(t.PanelFrom, t.PanelTo, 180).Border(1, t.PanelEdge).InsetShadow(0, 1, 0, 0, t.PanelHighlight).Children(func() {
			ui.Column(c.Key(title)).AlignItems(ui.Center).Gap(2).Transition(kit.Enter).Children(func() {
				ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(t.Text).LineHeight(1.35)
				ui.Text(c, detail).FontSize(12).TextColor(t.Muted).LineHeight(1.4)
			})
			if g.Total > 1 {
				ui.Row(c).Gap(6).Margin(9, 0, 0, 0).Label(cat.Format(copy.GuideStep, g.Step, g.Total)).Children(func() {
					for i := 1; i <= g.Total; i++ {
						color := t.Faint.Alpha(.4)
						if i == g.Step {
							color = t.Text
						}
						kit.Dot(c, color, 6)
					}
				})
			}
		})
		ui.Row(c).Absolute().Top(0).Left(0).Right(0).Justify(ui.Center).Children(func() {
			ui.Box(c).Radius(13).Background(t.Subtle).Children(func() { appTile(c, t, g) })
		})
		closeButton(c, t, store).Absolute().Right(6).Top(30).Radius(theme.RadiusPill)
	})
}

func instructions(cat copy.Catalog, g runtime.Guide) (string, string) {
	if g.Dragging {
		return cat.Text(copy.GuideDrop), ""
	}
	if g.Fallback {
		detail := copy.GuideFind
		if g.Pane == runtime.GuideScreenRecording {
			detail = copy.GuideRestart
		}
		return cat.Text(copy.GuideSwitch), cat.Format(detail, g.Name)
	}
	pane := copy.ComputerControl
	if g.Pane == runtime.GuideScreenRecording {
		pane = copy.ComputerScreen
	}
	return cat.Text(copy.GuideDrag), cat.Text(pane)
}

func appTile(c *ui.Context, t theme.Tokens, g runtime.Guide) {
	tile := ui.Row(c.Key("app")).Size(144, 48).Padding(0, 14, 0, 10).Gap(10).AlignItems(ui.Center).
		Radius(13).Background(t.Card).Border(1, t.Border).Shadow(0, 3, 8, 0, t.Scrim.Alpha(.15)).Label(g.Name).Cursor(ui.CursorGrab)
	if tile.Hovered() {
		tile.Background(t.FlatHover)
	}
	if g.Dragging {
		tile.Opacity(.32)
	}
	tile.DragDataFrom(func() transfer.Data {
		if g.Drag != nil {
			g.Drag(true, false)
		}
		return g.App
	}, transfer.DragOptions{Done: func(r transfer.Result) {
		if g.Drag != nil {
			g.Drag(false, r.Operation != transfer.None && !r.Canceled && r.Err == nil)
		}
	}})
	tile.Children(func() {
		ui.Image(c, icon(g)).Size(32, 32)
		ui.Text(c, g.Name).Grow(1).FontSize(14).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
		ui.Column(c).Gap(2.5).AccessHidden(true).Children(func() {
			for range 3 {
				ui.Row(c).Gap(3).Children(func() { kit.Dot(c, t.Faint, 2.5); kit.Dot(c, t.Faint, 2.5) })
			}
		})
	})
}
