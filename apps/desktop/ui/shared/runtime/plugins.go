package runtime

import (
	"encoding/json"
	"slices"
	"strings"

	"orb.local/core/domain"
	"orb.local/core/orbstyle"
)

// Plugins (ADR 031): what running plugins put in the window, read from
// State, and the actions their views run.

// OrbStyle is the Orb's design profile as the window shows it: the user's
// own, or the look of the theme they picked. A theme's whole profile
// replaces the user's; a bare accent replaces only the Orb's color.
func (s *Store) OrbStyle() orbstyle.Style {
	own := s.State.Settings.Orb
	th, ok := s.Theme()
	switch {
	case !ok:
		return own
	case th.Orb != nil:
		return *th.Orb
	case th.Accent != "":
		if next, err := own.Apply(orbstyle.Patch{Color: &th.Accent}); err == nil {
			return next
		}
	}
	return own
}

// Theme is the plugin theme the user picked, if it is still offered.
func (s *Store) Theme() (domain.Theme, bool) {
	id := s.State.Settings.Theme
	if id == "" {
		return domain.Theme{}, false
	}
	for _, th := range s.State.Themes {
		if th.ID == id {
			return th, true
		}
	}
	return domain.Theme{}, false
}

// Plugin finds a plugin by ID.
func (s *Store) Plugin(id domain.PluginID) (domain.Plugin, bool) {
	for _, p := range s.State.Plugins {
		if p.ID == id {
			return p, true
		}
	}
	return domain.Plugin{}, false
}

// Views are the views running plugins put in a slot, in their order.
func (s *Store) Views(slot domain.ViewSlot) []domain.PluginView {
	var out []domain.PluginView
	for _, v := range s.State.Views {
		if v.Slot == slot {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.PluginView) int {
		if a.Order != b.Order {
			return a.Order - b.Order
		}
		return strings.Compare(string(a.Plugin)+"/"+a.ID, string(b.Plugin)+"/"+b.ID)
	})
	return out
}

// View finds one plugin view.
func (s *Store) View(plugin domain.PluginID, id string) (domain.PluginView, bool) {
	for _, v := range s.State.Views {
		if v.Plugin == plugin && v.ID == id {
			return v, true
		}
	}
	return domain.PluginView{}, false
}

// SidebarPages are the plugin pages that asked for a sidebar row.
func (s *Store) SidebarPages() []domain.PluginView {
	var out []domain.PluginView
	for _, v := range s.Views(domain.SlotPage) {
		if v.Sidebar {
			out = append(out, v)
		}
	}
	return out
}

// PagePath is where a plugin page shows.
func PagePath(v domain.PluginView) string { return "/x/" + string(v.Plugin) + "/" + v.ID }

// PluginPath is a plugin's own page under Plugins.
func PluginPath(id domain.PluginID) string { return "/plugins/" + string(id) }

// PluginTools are the page tools running plugins offer on path.
func (s *Store) PluginTools(path string) []domain.PluginTool {
	var out []domain.PluginTool
	for _, t := range s.State.Tools {
		for _, p := range t.Pages {
			if p == "*" || p == path || (p != "/" && strings.HasPrefix(path, p+"/")) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// WithValue adds {"value": v} to an action's arguments, as a toggle,
// select or field does before its action runs.
func WithValue(a domain.ViewAction, v any) domain.ViewAction {
	args := map[string]any{}
	if len(a.Args) > 0 {
		_ = json.Unmarshal(a.Args, &args)
	}
	args["value"] = v
	a.Args, _ = json.Marshal(args)
	return a
}

// MergeArgs adds a page tool's arguments to its action's.
func MergeArgs(a domain.ViewAction, raw json.RawMessage) domain.ViewAction {
	args := map[string]json.RawMessage{}
	if len(a.Args) > 0 {
		_ = json.Unmarshal(a.Args, &args)
	}
	var extra map[string]json.RawMessage
	if json.Unmarshal(raw, &extra) == nil {
		for k, v := range extra {
			args[k] = v
		}
	}
	a.Args, _ = json.Marshal(args)
	return a
}

// RunView carries out a plugin view's action off the main thread, as a
// click's change does; a failure comes back as a notice. Opening a page
// is the window's own business and never reaches here.
func (s *Store) RunView(plugin domain.PluginID, view string, a domain.ViewAction) {
	go func() {
		if err := s.Orb.RunViewAction(plugin, view, a); err != nil {
			s.Fail(err)
		}
	}()
}

// Notice is a short message the window shows as a toast, with an optional
// action ("Undo"). Notices come from any goroutine; the window takes them
// each frame.
type Notice struct {
	Text string
	// Type is "error" for a failure, else empty.
	Type   string
	Label  string
	Action func()
}

// Notice queues a toast; safe from any goroutine.
func (s *Store) Notice(n Notice) {
	s.mu.Lock()
	s.notices = append(s.notices, n)
	s.mu.Unlock()
	s.Apply(func() {})
}

// Fail queues a failure as a toast; safe from any goroutine.
func (s *Store) Fail(err error) { s.Notice(Notice{Text: err.Error(), Type: "error"}) }

// TakeNotices returns the queued notices and clears them. Main thread.
func (s *Store) TakeNotices() []Notice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.notices
	s.notices = nil
	return out
}

// NewChanges returns the changes Orb made to itself since the last call,
// oldest first, so the window can say so once with an Undo. The first call
// only records where the history stands. Main thread.
func (s *Store) NewChanges() []domain.Change {
	changes := s.State.Changes
	if !s.changesSeen {
		s.changesSeen = true
		if len(changes) > 0 {
			s.lastChange = changes[0].ID
		}
		return nil
	}
	var out []domain.Change
	for _, c := range changes {
		if c.ID == s.lastChange {
			break
		}
		if c.By == domain.PluginOrb {
			out = append([]domain.Change{c}, out...)
		}
	}
	if len(changes) > 0 {
		s.lastChange = changes[0].ID
	}
	return out
}

// PluginAsk is the Feed post that asks the user about a plugin (turning it
// on, or permissions it newly needs), when one is open.
func (s *Store) PluginAsk(id domain.PluginID) (SurfaceSummary, bool) {
	for _, d := range s.Actions.Pending {
		if d.TopicKey == "plugin:"+string(id) {
			return d.SurfaceSummary, true
		}
	}
	for _, p := range s.Surface.Posts {
		if p.TopicKey == "plugin:"+string(id) {
			return p, true
		}
	}
	return SurfaceSummary{}, false
}
