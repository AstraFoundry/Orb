// Package sidebar is the window's flat left column: Orb itself and its feed,
// the goals the agents work toward with their sessions folded under them,
// the sessions that belong to no goal, and the pages for skills, triggers,
// memory and settings.
package sidebar

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/entities/session"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// perGroup is how many goals or loose sessions show before "Show more".
const perGroup = 6

// State is the sidebar's own state, kept by the app.
type State struct {
	// open holds the goals whose sessions are unfolded.
	open map[string]bool
	more map[string]bool
}

// Props wire the sidebar to navigation.
type Props struct {
	Path     string
	Navigate func(path string)
	NewTask  func(agent domain.AgentID)
}

// Render draws the sidebar.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props) ui.Element {
	if st.open == nil {
		st.open, st.more = map[string]bool{}, map[string]bool{}
	}
	cat := store.Copy()
	state := store.State
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	goals, orphans := store.GoalGroups()

	return ui.Column(c).Width(theme.SidebarWidth).FillHeight().Background(t.Sidebar).Children(func() {
		ui.Box(c).Height(top).FillWidth().DragWindow()
		ui.Column(c).PaddingX(10).Gap(2).Children(func() {
			home(c, t, store, cat, props)
			feedNav(c, t, cat, store.FeedBadge(), props)
		})
		ui.Scroll(c).Grow(1).PaddingX(10).PaddingY(14).Gap(14).Children(func() {
			goalList(c, t, state.Agents, goals, cat, st, props)
			if len(orphans) > 0 {
				loose(c, t, orphans, cat, st, props)
			}
		})
		ui.Column(c).PaddingX(10).PaddingY(10).Gap(2).Children(func() {
			nav(c, t, icons.WandSparkles, cat.Text(copy.NavSkills), "/skills", props, count(len(state.Skills)))
			nav(c, t, icons.Zap, cat.Text(copy.NavTriggers), "/triggers", props, enabledTriggers(state.Triggers))
			nav(c, t, icons.Bookmark, cat.Text(copy.NavMemory), "/memory", props, "")
			nav(c, t, icons.Settings, cat.Text(copy.NavSettings), "/settings", props, "")
		})
	})
}

func count(n int) string {
	if n == 0 {
		return ""
	}
	return itoa(n)
}

func enabledTriggers(ts []domain.Trigger) string {
	n := 0
	for _, t := range ts {
		if t.Enabled {
			n++
		}
	}
	return count(n)
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// row is a sidebar item: 32 DIPs, a neutral wash when hovered or chosen.
func row(c *ui.Context, t theme.Tokens, selected bool) ui.Element {
	e := ui.ButtonBase(c).Height(32).PaddingX(8).Gap(10).Radius(theme.RadiusControl - 2).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	switch {
	case selected:
		e.Background(t.FlatHover)
	case e.Hovered():
		e.Background(t.FlatFace)
	}
	if e.Pressed() {
		e.Scale(0.985, 0.985)
	}
	return e
}

func home(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, props Props) {
	selected := props.Path == "/" || props.Path == ""
	phase := store.State.Voice.Phase
	row(c, t, selected).Label(cat.Text(copy.NavHome)).OnClick(func() { props.Navigate("/") }).Children(func() {
		awake := phase != domain.VoiceOff && phase != ""
		mark := ui.Box(c).Size(16, 16)
		fill := mark.AnimateColor("fill", pick(awake, t.OrbLit, t.OrbPaper), ui.Animation{Duration: 400e6})
		mark.Radius(8).Background(fill).Border(1, pick(awake, t.OrbDeep.Alpha(0.35), t.Border))
		ui.Text(c, cat.Text(copy.AppName)).FontSize(theme.Body).FontWeight(600).TextColor(t.Text).Grow(1)
		ui.Text(c, cat.Text(phaseKey(phase))).FontSize(theme.Caption).TextColor(t.Faint).SingleLine()
	})
}

// feedNav is the feed's row under Orb's: what blocks on the user, counted
// beside a warning dot.
func feedNav(c *ui.Context, t theme.Tokens, cat copy.Catalog, blocking int, props Props) {
	selected := strings.HasPrefix(props.Path, "/feed")
	label := cat.Text(copy.NavFeed)
	e := row(c, t, selected).Label(label).OnClick(func() { props.Navigate("/feed") })
	if blocking > 0 {
		e.Tooltip(cat.Format(copy.FeedBlockingN, blocking))
	}
	e.Children(func() {
		ui.Icon(c, icons.Newspaper).Size(16, 16).TextColor(pick(selected, t.Text, t.Muted))
		ui.Text(c, label).FontSize(theme.Body).TextColor(pick(selected, t.Text, t.Muted)).Grow(1)
		if blocking > 0 {
			ui.Row(c.Key("badge")).Gap(5).AlignItems(ui.Center).Transition(kit.Enter).Children(func() {
				kit.Dot(c, t.Warning, 6)
				ui.Text(c, itoa(blocking)).FontSize(theme.Caption).FontWeight(600).TextColor(t.Text).FontFeatures("tnum")
			})
		}
	})
}

func phaseKey(p domain.VoicePhase) copy.Key {
	switch p {
	case domain.VoiceStarting:
		return copy.PhaseStarting
	case domain.VoiceListening:
		return copy.PhaseListening
	case domain.VoiceHearing:
		return copy.PhaseHearing
	case domain.VoiceThinking:
		return copy.PhaseThinking
	case domain.VoiceSpeaking:
		return copy.PhaseSpeaking
	}
	return copy.PhaseOff
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

// goalList is the goals, most urgent first, under a heading that carries
// the ready agents' marks, each one click from a new task.
func goalList(c *ui.Context, t theme.Tokens, agents []domain.Agent, goals []runtime.GoalSummary, cat copy.Catalog, st *State, props Props) {
	ui.Row(c).Height(28).PaddingX(8).Gap(2).AlignItems(ui.Center).Children(func() {
		kit.SectionTitle(c, t, cat.Text(copy.NavGoals)).Grow(1)
		for _, a := range agents {
			if a.Availability != domain.AgentReady || !a.Enabled {
				continue
			}
			a := a
			label := cat.Text(copy.NavNewTask) + " · " + a.Name
			e := ui.ButtonBase(c.Key(a.ID)).Size(24, 24).Radius(7).Center().Cursor(ui.CursorPointer).Label(label).Tooltip(label).
				OnClick(func() { props.NewTask(a.ID) }).Transition(kit.Enter)
			if e.Hovered() {
				e.Background(t.FlatFace)
			}
			if e.Pressed() {
				e.Scale(0.94, 0.94)
			}
			ink := pick(e.Hovered(), t.Text, t.Muted)
			e.Children(func() { agent.Mark(a.ID).Element(c, 14, ink) })
		}
	})
	if len(goals) == 0 {
		ui.Text(c, cat.Text(copy.OnbHandsNone)).FontSize(theme.Caption).TextColor(t.Faint).PaddingX(8).LineHeight(1.5)
		return
	}
	ui.Column(c).Gap(1).Children(func() {
		limit := len(goals)
		if !st.more["goals"] && limit > perGroup {
			limit = perGroup
		}
		for _, g := range goals[:limit] {
			goalRow(c.Key(g.Key), t, agents, cat, g, st, props)
		}
		if len(goals) > perGroup {
			more(c, t, cat, st, "goals")
		}
	})
}

// goalRow is a goal's status mark, title and agents' marks; who works on it
// and on which branch is in its tooltip. Clicking opens the goal and unfolds
// its sessions; clicking it again while shown folds them.
func goalRow(c *ui.Context, t theme.Tokens, agents []domain.Agent, cat copy.Catalog, g runtime.GoalSummary, st *State, props Props) {
	path := goal.Path(g)
	selected := props.Path == path || strings.HasPrefix(props.Path, "/feed/goal/"+string(g.ID)) && g.ID != ""
	foldable := len(g.Sessions) > 1 || len(g.Sessions) == 1 && path != "/session/"+string(g.Sessions[0].ID)
	// Unfolded by choice, or by default while one of its sessions is shown.
	open, chosen := st.open[g.Key]
	if !chosen {
		for _, s := range g.Sessions {
			open = open || strings.HasPrefix(props.Path, "/session/"+string(s.ID))
		}
	}
	open = open && foldable
	ui.Column(c).Gap(1).Transition(kit.Enter).Children(func() {
		e := row(c, t, selected).Label(g.Title).OnClick(func() {
			if foldable {
				st.open[g.Key] = !open || props.Path != path
			}
			props.Navigate(path)
		})
		if tip := goal.Tooltip(agents, g); tip != "" {
			e.Tooltip(tip)
		}
		e.Children(func() {
			goal.Mark(c, t, g)
			strong := g.Waiting() || g.Unread() > 0 || selected
			ui.Text(c, g.Title).FontSize(theme.Body).FontWeight(pick(strong, 500, 400)).TextColor(pick(strong, t.Text, t.Muted)).
				Grow(1).SingleLine().Ellipsis("…")
			goal.Agents(c, t, g.Agents, 13)
		})
		if !open {
			return
		}
		for _, s := range g.Sessions {
			sessionRow(c.Key(s.ID), t, cat, s, 30, props)
		}
	})
}

// loose is the open sessions no goal claims.
func loose(c *ui.Context, t theme.Tokens, sessions []domain.Session, cat copy.Catalog, st *State, props Props) {
	ui.Column(c).Gap(1).Children(func() {
		ui.Row(c).Height(28).PaddingX(8).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.NavOther))
		})
		limit := len(sessions)
		if !st.more["loose"] && limit > perGroup {
			limit = perGroup
		}
		for _, s := range sessions[:limit] {
			sessionRow(c.Key(s.ID), t, cat, s, 15, props)
		}
		if len(sessions) > perGroup {
			more(c, t, cat, st, "loose")
		}
	})
}

func more(c *ui.Context, t theme.Tokens, cat copy.Catalog, st *State, key string) {
	open := st.more[key]
	label := pick(open, cat.Text(copy.NavLess), cat.Text(copy.NavMore))
	ui.ButtonBase(c.Key("more-" + key)).Height(26).PaddingStart(32).AlignItems(ui.Center).Cursor(ui.CursorPointer).
		OnClick(func() { st.more[key] = !open }).Children(func() {
		ui.Text(c, label).FontSize(theme.Caption).TextColor(t.Faint)
	})
}

// sessionRow is a session's agent and title over what it is doing or did,
// with how long ago it last moved.
func sessionRow(c *ui.Context, t theme.Tokens, cat copy.Catalog, s domain.Session, inset float32, props Props) {
	path := "/session/" + string(s.ID)
	selected := strings.HasPrefix(props.Path, path)
	activity := session.Activity(s)
	e := row(c, t, selected).Height(pick(activity != "", float32(46), 32)).PaddingStart(inset).AlignItems(ui.Start).Label(s.Title).
		OnClick(func() { props.Navigate(path) }).Transition(kit.Enter)
	e.Children(func() {
		ui.Box(c).Margin(pick(activity != "", float32(8), 9), 0, 0, 0).Children(func() { session.Mark(c, t, s) })
		ui.Column(c).Grow(1).Gap(1).Justify(ui.Center).FillHeight().Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				strong := s.Unread > 0 || s.Status == domain.SessionWaiting || selected
				agent.Mark(s.AgentID).Element(c, 12, pick(strong, t.Text, t.Muted)).AccessHidden(true)
				ui.Text(c, s.Title).FontSize(theme.Body).FontWeight(pick(strong, 500, 400)).TextColor(pick(strong, t.Text, t.Muted)).
					Grow(1).SingleLine().Ellipsis("…")
				ui.Text(c, kit.Since(cat, s.UpdatedAt)).FontSize(theme.Caption - 0.5).TextColor(t.Faint).FontFeatures("tnum")
			})
			if activity != "" {
				color := t.Faint
				if s.Status == domain.SessionWaiting {
					color = t.Muted
				}
				ui.Text(c, activity).FontSize(theme.Caption).TextColor(color).SingleLine().Ellipsis("…")
			}
		})
	})
}

func nav(c *ui.Context, t theme.Tokens, icon *ui.SVG, label, path string, props Props, badge string) {
	selected := strings.HasPrefix(props.Path, path)
	row(c, t, selected).Label(label).OnClick(func() { props.Navigate(path) }).Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(pick(selected, t.Text, t.Muted))
		ui.Text(c, label).FontSize(theme.Body).TextColor(pick(selected, t.Text, t.Muted)).Grow(1)
		if badge != "" {
			ui.Text(c, badge).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		}
	})
}
