// Package sidebar is the window's flat left column: Orb itself, the agents
// it mounts with the sessions each is running, and the pages for skills,
// triggers, memory and settings.
package sidebar

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/session"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// perAgent is how many sessions an agent shows before "Show more".
const perAgent = 4

// State is the sidebar's own state, kept by the app.
type State struct {
	expanded map[domain.AgentID]bool
}

// Props wire the sidebar to navigation.
type Props struct {
	Path     string
	Navigate func(path string)
	NewTask  func(agent domain.AgentID)
}

// Render draws the sidebar.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props) ui.Element {
	if st.expanded == nil {
		st.expanded = map[domain.AgentID]bool{}
	}
	cat := store.Copy()
	state := store.State
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)

	return ui.Column(c).Width(theme.SidebarWidth).FillHeight().Background(t.Sidebar).Children(func() {
		ui.Box(c).Height(top).FillWidth().DragWindow()
		ui.Column(c).PaddingX(10).Gap(2).Children(func() {
			home(c, t, store, cat, props)
		})
		ui.Scroll(c).Grow(1).PaddingX(10).PaddingY(14).Gap(14).Children(func() {
			hands(c, t, state.Agents, state.Sessions, cat, st, props)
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

func hands(c *ui.Context, t theme.Tokens, agents []domain.Agent, sessions []domain.Session, cat copy.Catalog, st *State, props Props) {
	byAgent := map[domain.AgentID][]domain.Session{}
	for _, s := range session.ByAttention(sessions) {
		if s.Status == domain.SessionClosed {
			continue
		}
		byAgent[s.AgentID] = append(byAgent[s.AgentID], s)
	}
	// Agents with sessions, as groups; ready agents with none, as marks on
	// the heading's line, each one click from a new task.
	var idle []domain.Agent
	for _, a := range agents {
		if len(byAgent[a.ID]) == 0 && a.Availability == domain.AgentReady && a.Enabled {
			idle = append(idle, a)
		}
	}
	ui.Row(c).Height(28).PaddingX(8).Gap(2).AlignItems(ui.Center).Children(func() {
		kit.SectionTitle(c, t, cat.Text(copy.NavHands)).Grow(1)
		for _, a := range idle {
			a := a
			label := cat.Text(copy.NavNewTask) + " · " + a.Name
			e := ui.ButtonBase(c.Key(a.ID)).Size(26, 26).Radius(7).Center().Cursor(ui.CursorPointer).Label(label).Tooltip(label).
				OnClick(func() { props.NewTask(a.ID) }).Transition(kit.Enter)
			if e.Hovered() {
				e.Background(t.FlatFace)
			}
			if e.Pressed() {
				e.Scale(0.94, 0.94)
			}
			e.Children(func() { agent.Mark(a.ID).Element(c, 15, t.Text) })
		}
	})
	busy := 0
	for _, a := range agents {
		list := byAgent[a.ID]
		if len(list) == 0 {
			continue
		}
		busy++
		ui.Column(c.Key(a.ID)).Gap(1).Transition(kit.Enter).Children(func() {
			agentRow(c, t, a, cat, props)
			limit := len(list)
			if !st.expanded[a.ID] && limit > perAgent {
				limit = perAgent
			}
			for _, s := range list[:limit] {
				sessionRow(c.Key(s.ID), t, cat, s, props)
			}
			if len(list) > perAgent {
				open := st.expanded[a.ID]
				label := pick(open, cat.Text(copy.NavLess), cat.Text(copy.NavMore))
				ui.ButtonBase(c).Height(26).PaddingStart(40).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() { st.expanded[a.ID] = !open }).Children(func() {
					ui.Text(c, label).FontSize(theme.Caption).TextColor(t.Faint)
				})
			}
		})
	}
	if busy == 0 && len(idle) == 0 {
		ui.Text(c, cat.Text(copy.OnbHandsNone)).FontSize(theme.Caption).TextColor(t.Faint).PaddingX(8).LineHeight(1.5)
	}
}

func agentRow(c *ui.Context, t theme.Tokens, a domain.Agent, cat copy.Catalog, props Props) {
	r := ui.Row(c).Height(30).PaddingX(8).Gap(10).AlignItems(ui.Center)
	r.Children(func() {
		agent.Tile(c, t, a.ID, 22)
		ui.Text(c, a.Name).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).Grow(1).SingleLine()
		if a.Availability != domain.AgentReady {
			key, color := agent.Availability(t, a.Availability)
			kit.Dot(c, color, 6)
			ui.Text(c, cat.Text(key)).FontSize(theme.Caption).TextColor(t.Faint).SingleLine()
			return
		}
		add := kit.Ghost(c, t, icons.Plus, cat.Text(copy.NavNewTask)+" · "+a.Name).OnClick(func() { props.NewTask(a.ID) })
		add.Opacity(add.AnimateTo("shown", pick(r.Hovered() || add.Focused(), float32(1), 0), theme.Quick))
	})
}

// sessionRow is a session's title over what it is doing or did, with how
// long ago it last moved.
func sessionRow(c *ui.Context, t theme.Tokens, cat copy.Catalog, s domain.Session, props Props) {
	path := "/session/" + string(s.ID)
	selected := strings.HasPrefix(props.Path, path)
	activity := session.Activity(s)
	e := row(c, t, selected).Height(pick(activity != "", float32(46), 32)).PaddingStart(15).AlignItems(ui.Start).Label(s.Title).
		OnClick(func() { props.Navigate(path) }).Transition(kit.Enter)
	e.Children(func() {
		ui.Box(c).Margin(pick(activity != "", float32(8), 9), 0, 0, 0).Children(func() { session.Mark(c, t, s) })
		ui.Column(c).Grow(1).Gap(1).Justify(ui.Center).FillHeight().Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				strong := s.Unread > 0 || s.Status == domain.SessionWaiting || selected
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
