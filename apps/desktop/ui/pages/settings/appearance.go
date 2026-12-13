package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/orbstyle"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/orb"
)

// appearanceState is the section's own state: its dropdowns, and the
// gesture the preview plays when clicked.
type appearanceState struct {
	theme, material, eyes, mood kit.SelectState
	preview                     domain.Presence
}

// appearance is the Orb's design profile (ADR 028): a live Orb that shows
// every change as it is made, its color, material, eyes, resting mood and
// liveliness. Orb changes the same profile when asked to (set_appearance).
// Running plugins may offer named looks (ADR 031): picking one shows it in
// place of the user's own; changing anything here makes the look on show
// the user's own again, starting from it.
func appearance(c *ui.Context, t theme.Tokens, store *runtime.Store, st *appearanceState) {
	cat := store.Copy()
	style := store.OrbStyle()
	look := style.Resolved()
	set := func(f func(*orbstyle.Style)) {
		_ = store.Orb.UpdateSettings(func(x *application.Settings) {
			x.Orb = style
			f(&x.Orb)
			x.Theme = ""
		})
	}
	trailing := func() {
		if store.State.Settings.Orb != (orbstyle.Style{}) || store.State.Settings.Theme != "" {
			kit.Ghost(c, t, icons.RefreshCw, cat.Text(copy.AppearanceReset)).OnClick(func() {
				_ = store.Orb.UpdateSettings(func(x *application.Settings) { x.Orb, x.Theme = orbstyle.Style{}, "" })
			})
		}
	}
	ui.Column(c).FillWidth().Gap(theme.GapRelated).Children(func() {
		ui.Row(c).FillWidth().PaddingX(4).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.Appearance)).Grow(1)
			trailing()
		})
		kit.Rows(c, t, func() {
			ui.Row(c).FillWidth().Padding(16, 16).Gap(20).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(120, 112).Center().Children(func() {
					orb.Figure(c, t, orb.Props{
						Size: 88, Compact: true, Phase: domain.VoiceListening, Style: style, Presence: st.preview,
						Label: cat.Text(copy.AppearancePreview),
						OnToggle: func() {
							g := orbstyle.Gestures[int(st.preview.GestureID)%len(orbstyle.Gestures)]
							st.preview.Gesture, st.preview.GestureID = string(g), st.preview.GestureID+1
						},
					})
				})
				ui.Column(c).Grow(1).Gap(12).Children(func() {
					kit.Label(c, t, cat.Text(copy.AppearanceColor), cat.Text(copy.AppearanceColorD))
					ui.Row(c).Gap(8).Wrap().Children(func() {
						swatch(c, t, cat.Text(copy.AppearanceDefault), t.OrbLit, style.Color == "", func() {
							set(func(s *orbstyle.Style) { s.Color = "" })
						})
						for _, hex := range orbstyle.Swatches {
							rgb, _ := orbstyle.Parse(hex)
							swatch(c.Key(hex), t, cat.Text(copy.AppearanceColor)+" "+hex, orb.Color(rgb), strings.EqualFold(style.Color, hex), func() {
								set(func(s *orbstyle.Style) { s.Color = hex })
							})
						}
					})
				})
			})
			if themes := store.State.Themes; len(themes) > 0 {
				kit.Row(c.Key("theme")).Children(func() {
					kit.Label(c, t, cat.Text(copy.ThemeLabel), "")
					opts := []kit.Option{{Value: "", Label: cat.Text(copy.ThemeOwn)}}
					for _, th := range themes {
						opts = append(opts, kit.Option{Value: th.ID, Label: th.Name})
					}
					v := store.State.Settings.Theme
					if kit.Select(c, t, &st.theme, &v, opts).Label(cat.Text(copy.ThemeLabel)).Changed() {
						_ = store.Orb.UpdateSettings(func(x *application.Settings) { x.Theme = v })
					}
				})
			}
			choose := func(sel *kit.SelectState, label copy.Key, kind string, values []string, current string, apply func(*orbstyle.Style, string), hint copy.Key) {
				kit.Row(c.Key(kind)).Children(func() {
					h := ""
					if hint != "" {
						h = cat.Text(hint)
					}
					kit.Label(c, t, cat.Text(label), h)
					opts := make([]kit.Option, len(values))
					for i, v := range values {
						opts[i] = kit.Option{Value: v, Label: cat.Text(copy.Vocab(kind, v))}
					}
					v := current
					if kit.Select(c, t, sel, &v, opts).Label(cat.Text(label)).Changed() {
						set(func(s *orbstyle.Style) { apply(s, v) })
					}
				})
			}
			choose(&st.material, copy.AppearanceMaterial, "material", orbstyle.Names(orbstyle.Materials), string(look.Material),
				func(s *orbstyle.Style, v string) { s.Material = orbstyle.Material(v) }, "")
			choose(&st.eyes, copy.AppearanceEyes, "eyes", orbstyle.Names(orbstyle.EyeStyles), string(look.Eyes),
				func(s *orbstyle.Style, v string) { s.Eyes = orbstyle.Eyes(v) }, "")
			choose(&st.mood, copy.AppearanceMood, "mood", orbstyle.Names(orbstyle.Expressions), string(look.Mood),
				func(s *orbstyle.Style, v string) { s.Mood = orbstyle.Expression(v) }, copy.AppearanceMoodD)
			kit.Row(c).Children(func() {
				kit.Label(c, t, cat.Text(copy.AppearanceLively), cat.Text(copy.AppearanceLivelyD))
				levels := []int{25, orbstyle.DefaultLiveliness, 90}
				i := 1
				switch {
				case look.Liveliness < 45:
					i = 0
				case look.Liveliness > 75:
					i = 2
				}
				if kit.Segmented(c, &i, cat.Text(copy.AppearanceCalm), cat.Text(copy.AppearanceNatural), cat.Text(copy.AppearanceBright)).Label(cat.Text(copy.AppearanceLively)).Changed() {
					set(func(s *orbstyle.Style) { s.Liveliness = levels[i] })
				}
			})
		})
	})
}

// swatch is one color to pick: a disc, ringed while chosen.
func swatch(c *ui.Context, t theme.Tokens, label string, color ui.Color, chosen bool, pick func()) {
	b := ui.ButtonBase(c).Size(28, 28).Radius(14).Center().Cursor(ui.CursorPointer).Label(label).Tooltip(label).OnClick(pick)
	ring := t.Hairline
	if chosen {
		ring = t.Text
	} else if b.Hovered() {
		ring = t.Border
	}
	b.Border(2, ring).Children(func() {
		ui.Box(c).Size(20, 20).Radius(10).Background(color)
	})
}
