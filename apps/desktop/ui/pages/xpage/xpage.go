// Package xpage is a page a running plugin adds to the window (ADR 031,
// docs/plugins/ui-contract.md), at /x/{plugin}/{view}: the plugin's Orb View
// drawn with Orb's own components, or its web entry in a sandboxed frame,
// under the title the plugin gave it. The page says so plainly when its
// plugin is off or gone, and leads to the plugin.
package xpage

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/plugin"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// State is the pages' own state, kept per view.
type State struct {
	views map[string]*plugin.ViewState
}

// Props wire the page to the window.
type Props struct {
	Path     string
	Navigate func(path string)
}

// Of reads the plugin and view a path names.
func Of(path string) (domain.PluginID, string, bool) {
	rest, ok := strings.CutPrefix(path, "/x/")
	if !ok {
		return "", "", false
	}
	id, view, ok := strings.Cut(rest, "/")
	return domain.PluginID(id), view, ok && id != "" && view != ""
}

func (st *State) view(key string) *plugin.ViewState {
	if st.views == nil {
		st.views = map[string]*plugin.ViewState{}
	}
	vs, ok := st.views[key]
	if !ok {
		vs = &plugin.ViewState{}
		st.views[key] = vs
	}
	return vs
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props) {
	cat := store.Copy()
	id, name, _ := Of(props.Path)
	p, known := store.Plugin(id)
	v, ok := store.View(id, name)
	toPlugin := func() {
		if known {
			kit.Chip(c, t, plugin.Icon(p.Icon, icons.Puzzle), p.Name, func() { props.Navigate(runtime.PluginPath(id)) }).Margin(0, 0, 6, 0)
		}
	}
	if !ok || v.Slot != domain.SlotPage {
		title := cat.Text(copy.ViewPageOff)
		kit.Page(c, t, pick(known, p.Name, title), "", toPlugin, func() {
			kit.Card(c, t).Children(func() {
				kit.EmptyNote(c, t, title, cat.Text(copy.ViewPageOffD))
			})
		})
		return
	}
	kit.Page(c, t, v.Title, "", toPlugin, func() {
		switch {
		case v.Problem != "":
			kit.Card(c, t).Row().Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.CircleAlert).Size(16, 16).TextColor(t.Danger)
				ui.Text(c, v.Problem).FontSize(theme.Body).TextColor(t.Text).Grow(1)
			})
		case v.Tree != nil:
			plugin.View(c, t, cat, *v.Tree, plugin.ViewProps{
				State: st.view(string(id) + "/" + name),
				Open:  props.Navigate,
				Run:   func(a domain.ViewAction) { store.RunView(id, name, a) },
			})
		case v.Web != "":
			plugin.Web(c, t, store, v, 0)
		default:
			ui.Text(c, cat.Text(copy.ViewLoading)).FontSize(theme.Body).TextColor(t.Faint)
		}
	})
}

// Tools tell Orb what the page shows (ADR 013): the plugin, the view, and
// its text, so Orb can talk about it. What Orb may do here is the
// plugin's own page tools, which the window adds on every page.
func Tools(store *runtime.Store, props Props) runtime.PageDecl {
	id, name, _ := Of(props.Path)
	v, ok := store.View(id, name)
	ctx := map[string]any{"plugin": id, "view": name}
	if ok {
		ctx["title"] = v.Title
		if v.Tree != nil {
			ctx["shows"] = plugin.Text(*v.Tree)
		}
	} else {
		ctx["problem"] = "the plugin is off or gone"
	}
	return runtime.PageDecl{Title: pick(ok, v.Title, string(id)), Context: ctx}
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
