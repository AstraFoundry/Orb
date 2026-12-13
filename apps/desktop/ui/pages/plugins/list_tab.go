package plugins

import (
	"fmt"
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/plugin"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// list is the Plugins tab: one field that adds a plugin or asks Orb to make
// one, then the plugins in the order the user cares about: what needs them,
// what Orb made for itself, what they added, and last the parts Orb is
// made of.
func list(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props) {
	add(c, t, store, cat, st)
	var attention, orb, user, builtIn []domain.Plugin
	for _, p := range store.State.Plugins {
		switch {
		case p.Status == domain.PluginProposed || p.Status == domain.PluginInvalid || p.Status == domain.PluginFailed:
			attention = append(attention, p)
		case p.Source == domain.PluginBuiltIn:
			builtIn = append(builtIn, p)
		case p.Source == domain.PluginOrb:
			orb = append(orb, p)
		default:
			user = append(user, p)
		}
	}
	group := func(title, hint string, ps []domain.Plugin) {
		if len(ps) == 0 {
			return
		}
		kit.Group(c, t, "", func() {
			ui.Row(c).Gap(4).PaddingX(4).AlignItems(ui.Center).Children(func() {
				kit.SectionTitle(c, t, title)
				if hint != "" {
					kit.Hint(c, t, hint)
				}
			})
			kit.Rows(c, t, func() {
				for _, p := range ps {
					row(c.Key(string(p.ID)), t, store, cat, st, props, p)
				}
			})
		})
	}
	group(cat.Text(copy.PluginsAttention), "", attention)
	group(cat.Text(copy.PluginsMadeByOrb), "", orb)
	group(cat.Text(copy.PluginsAdded), "", user)
	if len(orb)+len(user)+len(attention) == 0 {
		kit.Card(c, t).Children(func() {
			kit.EmptyNote(c, t, cat.Text(copy.PluginsEmpty), cat.Text(copy.PluginsEmptyDetail))
		})
	}
	group(cat.Text(copy.PluginsBuiltIn), cat.Text(copy.PluginsBuiltInD), builtIn)
}

// looksLikeSource is whether the field holds where a plugin is (a folder, a
// git URL) rather than what Orb should make.
func looksLikeSource(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t") && !strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "~") {
		return false
	}
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, "./") ||
		strings.Contains(s, "://") || strings.HasPrefix(s, "git@") || strings.HasSuffix(s, ".git")
}

// add is the field at the top: a folder or a link adds that plugin; words
// ask Orb to make one for itself, as saying them would.
func add(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State) {
	text := strings.TrimSpace(st.source)
	install := looksLikeSource(text)
	submit := func() {
		if text == "" {
			return
		}
		st.source = ""
		if install {
			if err := store.Orb.InstallPlugin(text); err != nil {
				c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
			}
			return
		}
		store.Orb.Say(fmt.Sprintf(cat.Text(copy.PluginsMakeAsk), text))
	}
	field := ui.Row(c).FillWidth().Height(48).Radius(24).PaddingX(6).PaddingStart(16).Gap(8).AlignItems(ui.Center).Background(t.FlatFace)
	if files := field.DroppedFiles(); len(files) > 0 {
		st.source = files[0]
	}
	field.Children(func() {
		ui.Icon(c, pick(install || text == "", icons.Puzzle, icons.WandSparkles)).Size(16, 16).TextColor(t.Muted)
		ui.TextInput(c, &st.source).Placeholder(cat.Text(copy.PluginsInstallHint)).Grow(1).Height(36).
			Background(ui.Transparent).Border(0, ui.Transparent).FocusRing(false).FontSize(theme.Heading).
			PlaceholderColor(t.Faint).OnSubmit(submit)
		label := cat.Text(pick(install || text == "", copy.PluginsInstall, copy.PluginsMake))
		sunbeam.PrimaryButton(c, label).Height(36).Disabled(text == "").OnClick(submit)
	})
}

// row is one plugin: its tile, name and what it is for, a word when it is
// not simply running, and its switch. The row opens the plugin's page.
func row(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props, p domain.Plugin) {
	kit.Row(c).PaddingY(0).PaddingEnd(16).PaddingStart(0).Gap(0).Children(func() {
		open := ui.ButtonBase(c).Label(p.Name).Cursor(ui.CursorPointer).Grow(1).Shrink(1).Row().MinHeight(60).
			Padding(12, 12, 12, 16).Gap(12).AlignItems(ui.Center).OnClick(func() { props.Navigate(runtime.PluginPath(p.ID)) })
		open.Children(func() {
			plugin.Tile(c, t, p, 36)
			ui.Column(c).Grow(1).Shrink(1).Gap(3).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, p.Name).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text).SingleLine()
					if text, tone, ok := plugin.Status(cat, p); ok {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							kit.Dot(c, plugin.Tone(t, tone), 6)
							ui.Text(c, text).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
						})
					}
				})
				line := p.Description
				if len(p.Problems) > 0 {
					line = p.Problems[0].Message
				}
				if line != "" {
					ui.Text(c, line).FontSize(theme.Body).TextColor(t.Muted).SingleLine().Ellipsis("…")
				}
			})
			ui.Icon(c, icons.ChevronRight).Size(14, 14).TextColor(pick(open.Hovered(), t.Muted, t.Faint))
		})
		if open.Hovered() {
			open.Background(t.FlatFace)
		}
		switch {
		case switchable(p):
			on := shownOn(st, p)
			ui.Box(c).Width(12)
			if sunbeam.Switch(c, &on).Label(fmt.Sprintf("%s · %s", p.Name, cat.Text(pick(on, copy.PluginTurnOff, copy.PluginTurnOn)))).Changed() {
				enable(c, store, st, p, on)
			}
		case p.Protected:
			ui.Box(c).Size(28, 28).Center().Tooltip(cat.Text(copy.PluginProtected)).Description(cat.Text(copy.PluginProtected)).Children(func() {
				ui.Icon(c, icons.ShieldCheck).Size(15, 15).TextColor(t.Faint)
			})
		}
	})
}
