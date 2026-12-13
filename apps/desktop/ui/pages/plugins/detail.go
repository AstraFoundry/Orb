package plugins

import (
	"fmt"
	"net/url"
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

// detailState is what the user is doing on a plugin's page.
type detailState struct {
	removing bool
	views    map[string]*plugin.ViewState
	form     formState
}

// detail is a plugin's own page: what it is and who made it, anything that
// needs the user, the plugin's own view of how it is doing, what it adds
// to Orb, what it may do, its settings, and its versions with a way back
// to each.
func detail(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props, id domain.PluginID) {
	cat := store.Copy()
	back := func() { props.Navigate("/plugins") }
	p, ok := store.Plugin(id)
	if !ok {
		kit.SubPage(c, t, cat.Text(copy.PluginBack), back, cat.Text(copy.PluginNotFound), "", nil, func() {})
		return
	}
	trailing := func() {
		if switchable(p) {
			on := shownOn(st, p)
			ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(0, 0, 6, 0).Children(func() {
				ui.Text(c, cat.Text(pick(on, copy.PluginOn, copy.PluginOff))).FontSize(theme.Body).TextColor(t.Muted)
				if sunbeam.Switch(c, &on).Label(cat.Text(pick(on, copy.PluginTurnOff, copy.PluginTurnOn))).Changed() {
					enable(c, store, st, p, on)
				}
			})
		}
	}
	kit.SubPage(c, t, cat.Text(copy.PluginBack), back, p.Name, "", trailing, func() {
		about(c, t, cat, p)
		notices(c, t, store, props, p)
		ownViews(c, t, store, cat, st, props, p)
		adds(c, t, store, cat, props, p)
		permissions(c, t, cat, p)
		if p.Settings != nil && len(p.Settings.Schema) > 0 {
			kit.Group(c, t, cat.Text(copy.PluginSettings), func() {
				settingsForm(c, t, store, cat, &st.detail.form, p)
			})
		}
		versions(c, t, store, cat, p)
		footer(c, t, store, cat, st, props, p)
	})
}

// about is who made the plugin, its version, and what it is for.
func about(c *ui.Context, t theme.Tokens, cat copy.Catalog, p domain.Plugin) {
	ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Margin(-6, 0, 0, 0).Children(func() {
		plugin.Tile(c, t, p, 48)
		ui.Column(c).Grow(1).Shrink(1).Gap(4).Children(func() {
			if p.Description != "" {
				ui.Text(c, p.Description).FontSize(theme.Heading).TextColor(t.Text).LineHeight(1.4)
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				by := map[domain.PluginSource]copy.Key{domain.PluginBuiltIn: copy.PluginsBuiltIn, domain.PluginOrb: copy.PluginsMadeByOrb, domain.PluginUser: copy.PluginsAdded}[p.Source]
				meta := []string{cat.Text(by)}
				if p.Version != "" {
					meta = append(meta, fmt.Sprintf(cat.Text(copy.PluginVersion), p.Version))
				}
				ui.Text(c, strings.Join(meta, " · ")).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
			})
		})
	})
}

// notices are what the user should know before anything else: it waits
// for them in the Feed, it does not load, it broke, or it is a part Orb
// cannot do without.
func notices(c *ui.Context, t theme.Tokens, store *runtime.Store, props Props, p domain.Plugin) {
	cat := store.Copy()
	note := func(icon *ui.SVG, tone ui.Color, text string, action func()) {
		kit.Card(c, t).Row().Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(tone)
			ui.Text(c, text).FontSize(theme.Body).TextColor(t.Text).Grow(1)
			if action != nil {
				action()
			}
		})
	}
	switch {
	case p.Status == domain.PluginProposed:
		note(icons.Inbox, t.AccentInk, cat.Text(copy.PluginWaitingFeed), func() {
			sunbeam.Button(c, cat.Text(copy.PluginOpenFeed)).OnClick(func() {
				// Straight to the post that asks, where the answer is given.
				if post, ok := store.PluginAsk(p.ID); ok {
					props.Navigate("/feed/" + url.PathEscape(post.ID))
					return
				}
				props.Navigate("/feed")
			})
		})
	case p.Status == domain.PluginDraft:
		note(icons.Pencil, t.Muted, cat.Text(copy.PluginDrafting), nil)
	case p.Protected:
		note(icons.ShieldCheck, t.Muted, cat.Text(copy.PluginProtected), nil)
	case !p.Optional && p.Source == domain.PluginBuiltIn:
		note(icons.Info, t.Muted, cat.Text(copy.PluginRequired), nil)
	}
	if len(p.Problems) == 0 {
		return
	}
	kit.Group(c, t, cat.Text(copy.PluginProblems), func() {
		kit.Rows(c, t, func() {
			for i, pr := range p.Problems {
				kit.Row(c.Key(i)).AlignItems(ui.Start).Children(func() {
					ui.Icon(c, icons.CircleAlert).Size(15, 15).TextColor(t.Danger).Margin(2, 0, 0, 0)
					ui.Column(c).Grow(1).Shrink(1).Gap(3).Children(func() {
						ui.Text(c, pr.Message).FontSize(theme.Body).FontWeight(500).TextColor(t.Text)
						if pr.Hint != "" {
							ui.Text(c, pr.Hint).FontSize(theme.Body).TextColor(t.Muted)
						}
					})
					if pr.File != "" {
						where := pr.File
						if pr.Line > 0 {
							where = fmt.Sprintf("%s:%d", pr.File, pr.Line)
						}
						ui.Text(c, where).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Faint).SingleLine()
					}
				})
			}
		})
	})
}

// ownViews are the views the plugin draws on its own page, as how it is
// doing since its last version.
func ownViews(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props, p domain.Plugin) {
	for _, v := range store.Views(domain.SlotPluginDetail) {
		if v.Plugin != p.ID || v.Tree == nil {
			continue
		}
		v := v
		kit.Group(c.Key(v.ID), t, v.Title, func() {
			kit.Card(c, t).Padding(16).Children(func() {
				plugin.View(c, t, cat, *v.Tree, plugin.ViewProps{
					State: viewState(st, string(p.ID)+"/"+v.ID),
					Open:  props.Navigate,
					Run:   func(a domain.ViewAction) { store.RunView(v.Plugin, v.ID, a) },
				})
			})
		})
	}
}

func viewState(st *State, key string) *plugin.ViewState {
	if st.detail.views == nil {
		st.detail.views = map[string]*plugin.ViewState{}
	}
	vs, ok := st.detail.views[key]
	if !ok {
		vs = &plugin.ViewState{}
		st.detail.views[key] = vs
	}
	return vs
}

// adds is what the plugin brings to Orb, each with where to see it.
func adds(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, props Props, p domain.Plugin) {
	if len(p.Contributes) == 0 {
		return
	}
	kit.Group(c, t, cat.Text(copy.PluginAdds), func() {
		kit.Rows(c, t, func() {
			for i, k := range p.Contributes {
				k := k
				kit.Row(c.Key(i)).MinHeight(48).Children(func() {
					ui.Icon(c, plugin.KindIcon(k.Kind)).Size(15, 15).TextColor(t.Muted)
					ui.Text(c, k.Name).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1).Shrink(1).SingleLine().Ellipsis("…")
					// A patch says which part it tunes, and leads there.
					if k.Kind == domain.ContributePatch && k.Target != "" {
						if target, ok := store.Plugin(domain.PluginID(k.Target)); ok {
							kit.Chip(c, t, nil, target.Name, func() { props.Navigate(runtime.PluginPath(target.ID)) })
						}
					}
					if k.Kind == domain.ContributePage && p.Status == domain.PluginOn {
						if v, ok := store.View(p.ID, k.ID); ok {
							kit.Chip(c, t, nil, cat.Text(copy.PluginsOpen), func() { props.Navigate(runtime.PagePath(v)) })
						}
					}
					ui.Text(c, cat.Text(copy.Adds(k.Kind))).FontSize(theme.Caption).TextColor(t.Faint).SingleLine()
				})
			}
		})
	})
}

// permissions are what the plugin may do beyond its own folder, and
// whether the user allowed each.
func permissions(c *ui.Context, t theme.Tokens, cat copy.Catalog, p domain.Plugin) {
	if p.Source == domain.PluginBuiltIn {
		return
	}
	kit.Group(c, t, cat.Text(copy.PluginCan), func() {
		kit.Rows(c, t, func() {
			if len(p.Permissions) == 0 {
				kit.Row(c).MinHeight(48).Children(func() {
					ui.Icon(c, icons.Folder).Size(15, 15).TextColor(t.Muted)
					ui.Text(c, cat.Text(copy.PluginCanNothing)).FontSize(theme.Body + 1).TextColor(t.Text)
				})
				return
			}
			for i, pm := range p.Permissions {
				kit.Row(c.Key(i)).MinHeight(48).Children(func() {
					ui.Icon(c, plugin.PermissionIcon(pm.Kind)).Size(15, 15).TextColor(t.Muted)
					ui.Text(c, plugin.Can(cat, pm)).FontSize(theme.Body + 1).TextColor(t.Text).Grow(1).Shrink(1).SingleLine().Ellipsis("…")
					if pm.Granted {
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icons.Check).Size(13, 13).TextColor(t.Success)
							ui.Text(c, cat.Text(copy.PluginAllowed)).FontSize(theme.Caption).TextColor(t.Muted)
						})
					} else {
						ui.Text(c, cat.Text(copy.PluginNotAllowed)).FontSize(theme.Caption).TextColor(t.Faint)
					}
				})
			}
		})
	})
}

// versions are the plugin's generations, newest first, with how each did
// and a way to put any of them back.
func versions(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, p domain.Plugin) {
	if len(p.Generations) < 2 && (len(p.Generations) == 0 || p.Generations[0].Score == nil) {
		return
	}
	kit.Group(c, t, cat.Text(copy.PluginVersions), func() {
		kit.Rows(c, t, func() {
			for _, g := range p.Generations {
				g := g
				r := kit.Row(c.Key(g.N)).AlignItems(ui.Start)
				r.Children(func() {
					ui.Column(c).Grow(1).Shrink(1).Gap(3).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							title := fmt.Sprintf(cat.Text(copy.PluginGeneration), g.N)
							if g.Version != "" {
								title += " · " + g.Version
							}
							ui.Text(c, title).FontSize(theme.Body + 1).FontWeight(500).TextColor(t.Text)
							if g.Live {
								sunbeam.Badge(c, cat.Text(copy.PluginLive))
							}
						})
						if g.Note != "" {
							ui.Text(c, g.Note).FontSize(theme.Body).TextColor(t.Text).MaxLines(2).Ellipsis("…")
						}
						meta := []string{cat.Text(pick(g.By == domain.PluginOrb, copy.PluginByOrb, copy.PluginByYou)), kit.Since(cat, g.At)}
						if s := plugin.Score(cat, g.Score); s != "" {
							meta = append(meta, s)
						}
						if g.Score != nil && g.Score.Summary != "" {
							meta = append(meta, g.Score.Summary)
						}
						ui.Text(c, strings.Join(meta, " · ")).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
					})
					if !g.Live && p.Status != domain.PluginProposed {
						b := sunbeam.GhostButton(c, cat.Text(copy.PluginUseVersion))
						b.Opacity(b.AnimateTo("shown", pick(r.Hovered() || b.Focused(), float32(1), 0), theme.Quick))
						b.OnClick(func() {
							if err := store.Orb.RollbackPlugin(p.ID, g.N); err != nil {
								c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
							}
						})
					}
				})
			}
		})
	})
}

// footer is where the plugin's files are, reading them again, and taking
// the plugin away.
func footer(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props, p domain.Plugin) {
	if p.Source == domain.PluginBuiltIn {
		return
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Margin(4, 0, 0, 0).Children(func() {
		if p.Path != "" {
			ui.Icon(c, icons.Folder).Size(14, 14).TextColor(t.Faint)
			ui.Text(c, p.Path).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Faint).SingleLine().Ellipsis("…").Grow(1).Shrink(1).
				Tooltip(cat.Text(copy.PluginFolder)).Selectable()
		} else {
			ui.Box(c).Grow(1)
		}
		if p.Path != "" {
			sunbeam.GhostButton(c, cat.Text(copy.PluginReload)).OnClick(func() {
				if err := store.Orb.ReloadPlugin(p.ID); err != nil {
					c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
				}
			})
		}
		sunbeam.Button(c, cat.Text(copy.PluginRemove)).TextColor(t.Danger).OnClick(func() { st.detail.removing = true })
	})
	if !st.detail.removing {
		return
	}
	sunbeam.Dialog(c.Key("remove"), &st.detail.removing, fmt.Sprintf(cat.Text(copy.PluginRemoveAsk), p.Name), func() {
		ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			sunbeam.GhostButton(c, cat.Text(copy.PluginCancel)).OnClick(func() { st.detail.removing = false })
			sunbeam.Button(c, cat.Text(copy.PluginRemove)).TextColor(t.Danger).OnClick(func() {
				st.detail.removing = false
				if err := store.Orb.RemovePlugin(p.ID); err != nil {
					c.AddToast(ui.Toast{Title: err.Error(), Type: "error"})
					return
				}
				props.Navigate("/plugins")
			})
		})
	})
}
