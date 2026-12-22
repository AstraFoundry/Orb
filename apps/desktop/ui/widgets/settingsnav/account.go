package settingsnav

import (
	"bytes"
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// renderAccount draws the pinned account footer card and its sign-in / sign-out
// popup menu. Mirrors widgets/sidebar/account.go without importing that sibling
// package and omits Models/Plugins/Settings links because they sit directly
// above in the Settings directory.
func renderAccount(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, open *bool) {
	a := store.Account
	m := ui.MenuBase(c, open)
	trigger := m.Trigger.Height(40).FillWidth().PaddingX(8).Gap(9).Radius(theme.RadiusMD).Row().AlignItems(ui.Center).
		Cursor(ui.CursorPointer).Label(cat.Text(copy.AccountTitle))
	switch {
	case *open:
		trigger.Background(t.FlatHover)
	case trigger.Hovered():
		trigger.Background(t.FlatFace)
	}
	trigger.Children(func() {
		avatar(c, t, a, 24)
		ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
			ui.Text(c, accountTitle(cat, a)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			if sub := accountSubtitle(cat, a); sub != "" {
				ui.Text(c, sub).FontSize(theme.Caption - 0.5).TextColor(pick(a.Problem != "", t.Danger, t.Faint)).SingleLine().Ellipsis("…")
			}
		})
		if a.Busy() {
			ui.Spinner(c).Size(12, 12)
		} else {
			ui.Icon(c, icons.ChevronDown).Size(13, 13).TextColor(t.Faint)
		}
	})
	m.Popup(func(panel ui.Element) {
		sunbeam.PanelSurface(c, panel)
		panel.Radius(theme.RadiusCard).Padding(4).Gap(1).MinWidth(228)
		panel.Children(func() {
			sunbeam.Layer(sunbeam.Raised, func() {
				accountHeader(c, t, store, cat)
				if store.Accounts != nil && a.Stage == runtime.AccountSignedIn {
					ui.Box(c).Height(1).FillWidth().Margin(4, 6, 4, 6).Background(t.Hairline)
					item := m.Item().Height(32).PaddingX(10).Gap(10).Radius(theme.RadiusMD).Row().AlignItems(ui.Center).Cursor(ui.CursorPointer)
					if item.Hovered() || item.Highlighted() {
						item.Background(t.FlatFace)
					}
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

func accountHeader(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	a := store.Account
	ui.Column(c).Padding(10, 10, 8, 10).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			avatar(c, t, a, 32)
			ui.Column(c).Grow(1).Shrink(1).Gap(2).Children(func() {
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
			sunbeam.PrimaryButton(c.Key("sign-in"), cat.Text(copy.AccountSignIn)).Height(30).OnClick(store.Accounts.SignIn)
		}
	})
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
	return cat.Text(copy.AccountTitle)
}

func accountSubtitle(cat copy.Catalog, a runtime.Account) string {
	switch {
	case a.Problem != "":
		return a.Problem
	case a.Stage == runtime.AccountWaiting:
		return cat.Text(copy.AccountWaiting)
	case a.Stage == runtime.AccountChecking:
		return cat.Text(copy.AccountChecking)
	case a.Stage == runtime.AccountSignedIn && a.Name != "" && a.Email != "":
		return a.Email
	default:
		return ""
	}
}

func avatar(c *ui.Context, t theme.Tokens, a runtime.Account, size float32) ui.Element {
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

// pictures caches the last decoded avatar image to avoid re-decoding per frame.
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
