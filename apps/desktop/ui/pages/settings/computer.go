package settings

import (
	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Each action opens only its own macOS privacy pane.
func computerAccess(c *ui.Context, t theme.Tokens, store *runtime.Store) ui.Element {
	cat := store.Copy()
	return kit.Group(c, t, cat.Text(copy.ComputerTitle), func() {
		card := kit.Card(c.Key("computer"), t).Clip().Dividers(1, t.Hairline)
		// Read on entry, focus return and guide transitions, not on every frame.
		type snapshot struct {
			access               runtime.ComputerAccess
			pane                 runtime.GuidePane
			active, loaded, more bool
			visual               kit.SelectState
		}
		s := ui.Local(card, "grants", func() snapshot { return snapshot{} })
		active := c.WindowActive()
		if store.ReadAccess != nil && (!s.loaded || s.pane != store.Guide.Pane || active && !s.active) {
			s.access, s.loaded, s.pane = store.ReadAccess(), true, store.Guide.Pane
		}
		s.active = active
		a := s.access
		open := func(p runtime.GuidePane) {
			store.GuideFailed = store.OpenGuide == nil || !store.OpenGuide(p)
			s.loaded = false
		}
		row := func(pane runtime.GuidePane, name, hint copy.Key, icon *ui.SVG, granted bool) {
			kit.Row(c.Key(string(pane))).Children(func() {
				ui.Icon(c, icon).Size(17, 17).TextColor(t.Muted)
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					ui.Text(c, cat.Text(name)).FontSize(theme.Body + 1).TextColor(t.Text)
					if !granted {
						ui.Text(c, cat.Text(hint)).FontSize(theme.Body).TextColor(t.Muted)
					}
				})
				if granted {
					ui.Icon(c, icons.CircleCheck).Size(15, 15).TextColor(t.Success)
					ui.Text(c, cat.Text(copy.ComputerGranted)).FontSize(theme.Body).TextColor(t.Muted)
				} else {
					pending := store.Guide.Pane == pane && store.Guide.Shown == 0
					key := copy.ComputerOpen
					if pending {
						key = copy.ComputerOpening
					}
					sunbeam.Button(c, cat.Text(key)).Label(cat.Format(copy.ComputerOnly, cat.Text(name))).Disabled(pending).OnClick(func() { open(pane) })
				}
			})
		}
		card.Children(func() {
			if store.ReadAccess == nil {
				screenViewing(c, t, store, &s.visual)
				return
			}
			if a.Unbundled {
				kit.Row(c).Children(func() { ui.Text(c, cat.Text(copy.ComputerBundle)).FontSize(theme.Body).TextColor(t.Muted) })
				screenViewing(c, t, store, &s.visual)
				return
			}
			row(runtime.GuideScreenRecording, copy.ComputerScreen, copy.ComputerScreenHint, icons.Eye, a.ScreenRecording)
			row(runtime.GuideAccessibility, copy.ComputerControl, copy.ComputerControlHint, icons.Hand, a.Accessibility)
			if a.ScreenRecording && a.Accessibility && store.SetComputerPolicy != nil {
				viewingOff := store.State.Settings.Visual == "off" || store.State.Settings.Visual == ""
				kit.Row(c.Key("control")).Children(func() {
					kit.Label(c, t, cat.Text(copy.ControlMode), cat.Text(copy.ControlHint))
					key := copy.ControlMore
					if s.more {
						key = copy.ControlLess
					}
					sunbeam.GhostButton(c, cat.Text(key)).OnClick(func() { s.more = !s.more })
					if viewingOff {
						ui.Text(c, cat.Text(copy.VisualOff)).FontSize(theme.Body).TextColor(t.Muted)
						return
					}
					enabled := store.ComputerEnabled
					if sunbeam.Switch(c, &enabled).Label(cat.Text(copy.ControlMode)).Changed() {
						store.SetComputerPolicy(enabled, false)
					}
				})
				if s.more && store.ComputerEnabled && !viewingOff {
					kit.Row(c.Key("auto-navigation")).Children(func() {
						kit.Label(c, t, cat.Text(copy.ControlAutomatic), cat.Text(copy.ControlAutomaticHint))
						automatic := store.AutoNavigation
						if sunbeam.Switch(c, &automatic).Label(cat.Text(copy.ControlAutomatic)).Changed() {
							store.SetComputerPolicy(true, automatic)
						}
					})
					if store.SetShareFrames != nil && store.State.Settings.Visual == "live" {
						kit.Row(c.Key("share-frames")).Children(func() {
							ui.Text(c, cat.Text(copy.ControlStream)).Grow(1).FontSize(theme.Body).TextColor(t.Text)
							sharing := store.ShareFrames
							if sunbeam.Switch(c, &sharing).Label(cat.Text(copy.ControlStream)).Changed() {
								store.SetShareFrames(sharing)
							}
						})
					}
				}
				if s.more || viewingOff {
					screenViewing(c, t, store, &s.visual)
				}
				if s.more && store.SetControlOptions != nil {
					kit.Row(c).Children(func() {
						ui.Text(c, cat.Text(copy.ControlPace)).Grow(1).FontSize(theme.Body).TextColor(t.Text)
						i := store.ComputerSpeed
						if kit.Segmented(c, &i, cat.Text(copy.ControlSlow), cat.Text(copy.ControlBalanced), cat.Text(copy.ControlFast)).Label(cat.Text(copy.ControlPace)).Changed() {
							store.SetControlOptions(i, store.AutoScroll)
						}
					})
					if !store.AutoNavigation {
						kit.Row(c.Key("auto-scroll")).Children(func() {
							ui.Text(c, cat.Text(copy.ControlScroll)).Grow(1).FontSize(theme.Body).TextColor(t.Text)
							scroll := store.AutoScroll
							if sunbeam.Switch(c, &scroll).Label(cat.Text(copy.ControlScroll)).Changed() {
								store.SetControlOptions(store.ComputerSpeed, scroll)
							}
						})
					}
				}
				return
			}
			screenViewing(c, t, store, &s.visual)
			if store.GuideFailed {
				kit.Row(c).Children(func() { ui.Text(c, cat.Text(copy.ComputerFailed)).FontSize(theme.Body).TextColor(t.Muted) })
			}
		})
	})
}

// Screen viewing remains available without an Accessibility grant.
func screenViewing(c *ui.Context, t theme.Tokens, store *runtime.Store, sel *kit.SelectState) {
	cat := store.Copy()
	s := store.State.Settings
	kit.Row(c.Key("screen-viewing")).Children(func() {
		hint := ""
		if s.Visual == "on-demand" {
			hint = cat.Text(copy.VisualOnDemandD)
		}
		if s.Visual == "live" {
			hint = cat.Text(copy.VisualLiveD)
		}
		kit.Label(c, t, cat.Text(copy.SettingsVisual), hint)
		v := s.Visual
		if v == "" {
			v = "off"
		}
		opts := []kit.Option{
			{Value: "off", Label: cat.Text(copy.VisualOff), Mark: icons.Mark{SVG: icons.Eye}},
			{Value: "on-demand", Label: cat.Text(copy.VisualOnDemand), Mark: icons.Mark{SVG: icons.Eye}},
			{Value: "live", Label: cat.Text(copy.VisualLive), Mark: icons.Mark{SVG: icons.Radio}},
		}
		if kit.Select(c, t, sel, &v, opts).Label(cat.Text(copy.SettingsVisual)).Changed() {
			_ = store.Orb.UpdateSettings(func(x *application.Settings) { x.Visual = v })
		}
	})
}
