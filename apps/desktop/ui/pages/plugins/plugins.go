// Package plugins is the page of everything Orb is made of and can use
// (ADR 031), in four tabs: Plugins (what Orb made for itself, what the user
// added, and Orb's own built-in parts), Skills (websites, apps, tools and
// instructions Orb knows how to use), Connectors (the tool servers it can
// call) and History (every change to Orb, by the user or by Orb, with a way
// back). A plugin opens on its own page, /plugins/{id}. Whatever Orb took
// over from another agent's setup sits here as its own, with no mark of
// where it came from.
package plugins

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Tabs of the page.
const (
	TabPlugins = iota
	TabSkills
	TabConnectors
	TabHistory
)

// tabNames are the tabs as Orb names them in page tools.
var tabNames = []string{"plugins", "skills", "connectors", "history"}

// State is the page's own state.
type State struct {
	// Tab is the tab shown.
	Tab    int
	target string
	source string
	// flips are switches the user flipped, shown flipped until Orb's state
	// catches up.
	flips  map[domain.PluginID]flip
	detail detailState
}

type flip struct {
	on    bool
	since time.Time
}

// Props wire the page to the window.
type Props struct {
	// Path is the page's path: "/plugins", or "/plugins/{id}" for a plugin.
	Path     string
	Navigate func(path string)
}

// PluginOf reads the plugin a path names, if it names one.
func PluginOf(path string) (domain.PluginID, bool) {
	id, ok := strings.CutPrefix(path, "/plugins/")
	return domain.PluginID(id), ok && id != ""
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props) {
	if id, ok := PluginOf(props.Path); ok {
		detail(c.Key("plugin/"+string(id)), t, store, st, props, id)
		return
	}
	cat := store.Copy()
	kit.Page(c, t, cat.Text(copy.NavPlugins), "", func() {
		kit.Segmented(c, &st.Tab, cat.Text(copy.PluginsTabPlugins), cat.Text(copy.PluginsSkills),
			cat.Text(copy.PluginsConnectors), cat.Text(copy.PluginsTabHistory))
	}, func() {
		// Switching tabs swaps the content at once: nothing fades or rises.
		ui.Column(c.Key(st.Tab)).FillWidth().Gap(theme.GapGroup).Children(func() {
			switch st.Tab {
			case TabSkills:
				skills(c, t, store, cat, st)
			case TabConnectors:
				connectors(c, t, store, cat)
			case TabHistory:
				history(c, t, store, cat, props)
			default:
				list(c, t, store, cat, st, props)
			}
		})
	})
}

// enable turns a plugin on or off from a switch, keeping the switch where
// the user put it until Orb's state says so; a refusal comes back as a
// toast.
func enable(c *ui.Context, store *runtime.Store, st *State, p domain.Plugin, on bool) {
	if st.flips == nil {
		st.flips = map[domain.PluginID]flip{}
	}
	st.flips[p.ID] = flip{on: on, since: time.Now()}
	id := p.ID
	go func() {
		if err := store.Orb.EnablePlugin(id, on); err != nil {
			store.Fail(err)
			store.Apply(func() { delete(st.flips, id) })
		}
	}()
}

// shownOn is whether a plugin's switch shows on: its state, or the user's
// flip while Orb catches up.
func shownOn(st *State, p domain.Plugin) bool {
	on := p.Status == domain.PluginOn
	if f, ok := st.flips[p.ID]; ok {
		if f.on == on || time.Since(f.since) > 4*time.Second {
			delete(st.flips, p.ID)
		} else {
			return f.on
		}
	}
	return on
}

// switchable is whether the user can turn a plugin on and off from a
// switch: not a part Orb needs, not one with problems, not one waiting in
// the Feed (the Feed is where that is answered).
func switchable(p domain.Plugin) bool {
	if !p.Optional {
		return false
	}
	switch p.Status {
	case domain.PluginOn, domain.PluginOff, domain.PluginFailed:
		return true
	}
	return false
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
