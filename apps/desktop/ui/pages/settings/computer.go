package settings

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Like Grok Bot's Computer settings, show both grants and one guided action.
// Individual links let someone who only wants screen viewing skip control.
// System consents are personal actions, never exposed as page tools.
func computerAccess(c *ui.Context, t theme.Tokens, store *runtime.Store) {
	if store.ReadAccess == nil {
		return
	}
	cat := store.Copy()
	kit.Group(c, t, cat.Text(copy.ComputerTitle), func() {
		card := kit.Card(c.Key("computer"), t).Clip().Dividers(1, t.Hairline)
		// Read on entry, focus return and guide transitions, not on every frame.
		type snapshot struct {
			access         runtime.ComputerAccess
			pane           runtime.GuidePane
			active, loaded bool
		}
		s := ui.Local(card, "grants", func() snapshot { return snapshot{} })
		active := c.WindowActive()
		if !s.loaded || s.pane != store.Guide.Pane || active && !s.active {
			s.access, s.loaded, s.pane = store.ReadAccess(), true, store.Guide.Pane
		}
		s.active = active
		a := s.access
		both := !a.ScreenRecording && !a.Accessibility
		open := func(p runtime.GuidePane) {
			store.GuideFailed = store.OpenGuide == nil || !store.OpenGuide(p)
			s.loaded = false
		}
		row := func(pane runtime.GuidePane, name, hint copy.Key, icon *ui.SVG, granted bool) {
			kit.Row(c.Key(string(pane))).Children(func() {
				ui.Icon(c, icon).Size(17, 17).TextColor(t.Muted)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, cat.Text(name)).FontSize(theme.Body + 1).TextColor(t.Text)
					ui.Text(c, cat.Text(hint)).FontSize(theme.Body).TextColor(t.Muted)
				})
				if granted {
					ui.Icon(c, icons.CircleCheck).Size(15, 15).TextColor(t.Success)
					ui.Text(c, cat.Text(copy.ComputerGranted)).FontSize(theme.Body).TextColor(t.Muted)
				} else {
					ui.Text(c, cat.Text(copy.ComputerMissing)).FontSize(theme.Body).TextColor(t.Muted)
					if both {
						kit.Ghost(c, t, icons.ArrowUpRight, cat.Format(copy.ComputerOnly, cat.Text(name))).OnClick(func() { open(pane) })
					}
				}
			})
		}
		card.Children(func() {
			if a.Unbundled {
				kit.Row(c).Children(func() { ui.Text(c, cat.Text(copy.ComputerBundle)).FontSize(theme.Body).TextColor(t.Muted) })
				return
			}
			row(runtime.GuideScreenRecording, copy.ComputerScreen, copy.ComputerScreenHint, icons.Eye, a.ScreenRecording)
			row(runtime.GuideAccessibility, copy.ComputerControl, copy.ComputerControlHint, icons.Hand, a.Accessibility)
			if a.ScreenRecording && a.Accessibility {
				return
			}
			kit.Row(c).Children(func() {
				hint := copy.ComputerOne
				if both {
					hint = copy.ComputerBoth
				}
				if store.GuideFailed {
					hint = copy.ComputerFailed
				}
				ui.Text(c, cat.Text(hint)).Grow(1).FontSize(theme.Body).LineHeight(1.4).TextColor(t.Muted)
				key := copy.ComputerOpen
				pending := store.Guide.Pane.Takes() && store.Guide.Shown == 0
				if pending {
					key = copy.ComputerOpening
				}
				sunbeam.PrimaryButton(c, cat.Text(key)).Disabled(pending).OnClick(func() { open(runtime.GuideComputer) })
			})
		})
	})
}
