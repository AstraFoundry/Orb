package sidebar

import (
	"bytes"
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// menuOpen is the avatar menu's open flag. Main thread.
var menuOpen bool

// account is the foot of the sidebar (ADR 025): the user's avatar and
// name, or Sign in. It opens one menu that holds the account and the pages
// a user visits rarely: Models, Plugins and Settings.
func account(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, props Props) {
	a := store.Account
	m := ui.MenuBase(c, &menuOpen)
	inside := strings.HasPrefix(props.Path, "/models") || strings.HasPrefix(props.Path, "/plugins") || strings.HasPrefix(props.Path, "/settings")
	trigger := m.Trigger.Height(40).PaddingX(8).Gap(10).Radius(theme.RadiusControl - 2).Row().AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Label(cat.Text(copy.AccountMenu))
	switch {
	case menuOpen || inside:
		trigger.Background(t.FlatHover)
	case trigger.Hovered():
		trigger.Background(t.FlatFace)
	}
	trigger.Children(func() {
		Avatar(c, t, a, 24)
		ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
			ui.Text(c, accountTitle(cat, a)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			if a.Busy() {
				ui.Text(c, cat.Text(pick(a.Stage == runtime.AccountWaiting, copy.AccountWaiting, copy.AccountChecking))).
					FontSize(theme.Caption - 0.5).TextColor(t.Faint).SingleLine().Ellipsis("…")
			}
		})
		switch {
		case props.Hints:
			// The menu's pages keep their shortcuts in sight while ⌘ is held.
			kit.Keys(c, "⌘", "5", "6", "7")
		case a.Busy():
			ui.Spinner(c).Size(12, 12)
		default:
			ui.Icon(c, icons.ChevronDown).Size(13, 13).TextColor(t.Faint)
		}
	})
	m.Popup(func(panel ui.Element) {
		sunbeam.PanelSurface(c, panel)
		panel.Radius(theme.RadiusCard).Padding(4).Gap(1).MinWidth(236)
		panel.Children(func() {
			sunbeam.Layer(sunbeam.Raised, func() {
				header(c, t, store, cat)
				separator(c, t)
				page(c, t, m, icons.CPU, cat.Text(copy.NavModels), "/models", "5", "", props)
				page(c, t, m, icons.Puzzle, cat.Text(copy.NavPlugins), "/plugins", "6", count(len(store.State.Skills)+len(store.State.Connectors)), props)
				page(c, t, m, icons.Settings, cat.Text(copy.NavSettings), "/settings", "7", "", props)
				if store.Accounts != nil && a.Stage == runtime.AccountSignedIn {
					separator(c, t)
					item := menuItem(c, t, m)
					item.Children(func() {
						ui.Icon(c, icons.LogOut).Size(15, 15).TextColor(t.Muted)
						ui.Text(c, cat.Text(copy.AccountSignOut)).FontSize(theme.Body).TextColor(t.Text).Grow(1)
					})
					if item.Clicked() {
						store.Accounts.SignOut()
					}
				}
			})
		})
	})
}

// header is the account at the top of the menu: who is signed in, or the
// way to sign in and that nothing needs it.
func header(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	a := store.Account
	ui.Column(c).Padding(10, 10, 8, 10).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			Avatar(c, t, a, 32)
			ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
				// The button below says Sign in; the header names the account.
				title := accountTitle(cat, a)
				if a.Stage != runtime.AccountSignedIn {
					title = cat.Text(copy.AccountTitle)
				}
				ui.Text(c, title).FontSize(theme.Body).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
				detail := a.Email
				if a.Stage != runtime.AccountSignedIn {
					detail = cat.Text(copy.AccountLocal)
				}
				if a.Problem != "" {
					detail = a.Problem
				}
				if detail != "" {
					ui.Text(c, detail).FontSize(theme.Caption).TextColor(pick(a.Problem != "", t.Danger, t.Muted)).MaxLines(2).Ellipsis("…")
				}
			})
		})
		if store.Accounts == nil || a.Stage == runtime.AccountSignedIn {
			return
		}
		switch a.Stage {
		case runtime.AccountWaiting:
			sunbeam.Button(c.Key("cancel-sign-in"), cat.Text(copy.AccountCancel)).Height(30).OnClick(store.Accounts.CancelSignIn)
		case runtime.AccountSignedOut:
			// Signing in is the menu's one primary action while signed out.
			sunbeam.PrimaryButton(c.Key("sign-in"), cat.Text(copy.AccountSignIn)).Height(30).OnClick(store.Accounts.SignIn)
		}
	})
}

// page is a menu item that opens a page, with its shortcut while ⌘ is held
// and its count otherwise.
func page(c *ui.Context, t theme.Tokens, m ui.MenuParts, icon *ui.SVG, label, path, key, badge string, props Props) {
	selected := strings.HasPrefix(props.Path, path)
	item := menuItem(c, t, m)
	if selected {
		item.Background(t.FlatHover)
	}
	item.Children(func() {
		ui.Icon(c, icon).Size(15, 15).TextColor(pick(selected, t.Text, t.Muted))
		ui.Text(c, label).FontSize(theme.Body).TextColor(t.Text).Grow(1)
		if props.Hints {
			kit.Keys(c, "⌘", key)
		} else if badge != "" {
			ui.Text(c, badge).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		}
	})
	if item.Clicked() {
		menuOpen = false
		props.Navigate(path)
	}
}

func menuItem(c *ui.Context, t theme.Tokens, m ui.MenuParts) ui.Element {
	item := m.Item().Height(32).PaddingX(10).Gap(10).Radius(theme.RadiusControl - 2).Row().AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if item.Hovered() || item.Highlighted() {
		item.Background(t.FlatFace)
	}
	return item
}

func separator(c *ui.Context, t theme.Tokens) {
	ui.Box(c).Height(1).FillWidth().Margin(4, 6, 4, 6).Background(t.Hairline)
}

func accountTitle(cat copy.Catalog, a runtime.Account) string {
	switch {
	case a.Name != "":
		return a.Name
	case a.Email != "":
		return a.Email
	case a.Stage == runtime.AccountSignedIn:
		return cat.Text(copy.AccountTitle)
	}
	return cat.Text(copy.AccountSignIn)
}

// Avatar is the profile picture, or the name's initial on a color of its
// own, or the person glyph while signed out (ported from Arion's signin
// feature).
func Avatar(c *ui.Context, t theme.Tokens, a runtime.Account, size float32) ui.Element {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		name = strings.TrimSpace(a.Email)
	}
	bitmap := picture(a.Picture)
	if name == "" && bitmap == nil {
		disc := ui.Box(c).Size(size, size).Radius(size / 2).Background(t.FlatHover).Justify(ui.Center).AlignItems(ui.Center)
		disc.Children(func() { ui.Icon(c, icons.CircleUser).Size(size*0.7, size*0.7).TextColor(t.Muted) })
		return disc
	}
	return ui.Avatar(c, name, bitmap).Size(size, size).FontSize(size / 2.25)
}

// pictures keeps the last decoded picture: decoding is not free.
var pictures struct {
	data   []byte
	bitmap *ui.Bitmap
}

func picture(data []byte) *ui.Bitmap {
	if len(data) == 0 {
		return nil
	}
	if !bytes.Equal(pictures.data, data) {
		pictures.data = data
		pictures.bitmap, _ = ui.DecodeBitmap(data)
	}
	return pictures.bitmap
}
