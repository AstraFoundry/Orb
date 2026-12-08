// Package plugins is the page of what Orb can use for the user, in two tabs:
// Skills (websites, apps, tools and instructions Orb knows how to use) and
// Connectors (the tool servers it can call). Whatever Orb took over from
// another agent's setup sits here as its own, with no mark of where it came
// from.
package plugins

import (
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Tabs of the page.
const (
	TabSkills = iota
	TabConnectors
)

// State is the page's own state.
type State struct {
	// Tab is the tab shown.
	Tab    int
	target string
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State) {
	cat := store.Copy()
	kit.Page(c, t, cat.Text(copy.NavPlugins), "", func() {
		kit.Segmented(c, &st.Tab, cat.Text(copy.PluginsSkills), cat.Text(copy.PluginsConnectors))
	}, func() {
		// Switching tabs swaps the content at once: nothing fades or rises.
		ui.Column(c.Key(st.Tab)).FillWidth().Gap(theme.GapGroup).Children(func() {
			if st.Tab == TabConnectors {
				connectors(c, t, store, cat)
				return
			}
			skills(c, t, store, cat, st)
		})
	})
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
