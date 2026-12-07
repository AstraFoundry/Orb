// Package sidebar is the window's flat left column: Orb itself and its feed,
// the goals Orb works toward with their branch tasks folded under them, and
// the pages for skills, triggers, memory and settings.
package sidebar

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// perGroup is how many goals show before "Show more".
const perGroup = 6

// State is the sidebar's own state, kept by the app.
type State struct {
	// open holds the goals whose branches are unfolded by choice.
	open map[string]bool
	more map[string]bool
}

// Props wire the sidebar to navigation.
type Props struct {
	Path     string
	Navigate func(path string)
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
	goals := store.Goals()

	return ui.Column(c).Width(theme.SidebarWidth).FillHeight().Background(t.Sidebar).Children(func() {
		ui.Box(c).Height(top).FillWidth().DragWindow()
		ui.Column(c).PaddingX(10).Gap(2).Children(func() {
			home(c, t, store, cat, props)
			feedNav(c, t, cat, store.FeedBadge(), props)
		})
		ui.Scroll(c).Grow(1).PaddingX(10).PaddingY(14).Gap(14).Children(func() {
			goalList(c, t, goals, cat, st, props)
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

// goalList is the goals, most urgent first.
func goalList(c *ui.Context, t theme.Tokens, goals []runtime.GoalSummary, cat copy.Catalog, st *State, props Props) {
	ui.Row(c).Height(28).PaddingX(8).AlignItems(ui.Center).Children(func() {
		kit.SectionTitle(c, t, cat.Text(copy.NavGoals))
	})
	if len(goals) == 0 {
		ui.Text(c, cat.Text(copy.GoalNone)).FontSize(theme.Caption).TextColor(t.Faint).PaddingX(8).LineHeight(1.5)
		return
	}
	ui.Column(c).Gap(1).Children(func() {
		limit := len(goals)
		if !st.more["goals"] && limit > perGroup {
			limit = perGroup
		}
		for _, g := range goals[:limit] {
			goalRow(c.Key(g.Key), t, cat, g, st, props)
		}
		if len(goals) > perGroup {
			more(c, t, cat, st, "goals")
		}
	})
}

// goalRow is a goal's status mark, title and how many branches are done.
// Clicking opens the goal and unfolds its branches; clicking it again while
// shown folds them.
func goalRow(c *ui.Context, t theme.Tokens, cat copy.Catalog, g runtime.GoalSummary, st *State, props Props) {
	path := goal.Path(g)
	selected := strings.HasPrefix(props.Path, path)
	foldable := len(g.Tasks) > 0
	// Unfolded by choice, or by default while the goal is shown.
	open, chosen := st.open[g.Key]
	if !chosen {
		open = selected
	}
	open = open && foldable
	ui.Column(c).Gap(1).Transition(kit.Enter).Children(func() {
		e := row(c, t, selected).Label(g.Title).OnClick(func() {
			if foldable {
				st.open[g.Key] = !open || !selected
			}
			props.Navigate(path)
		})
		if now := goal.Now(cat, g); now != "" {
			e.Tooltip(now)
		}
		e.Children(func() {
			goal.Mark(c, t, g)
			strong := g.Waiting() || g.Unread() > 0 || selected
			ui.Text(c, g.Title).FontSize(theme.Body).FontWeight(pick(strong, 500, 400)).TextColor(pick(strong, t.Text, t.Muted)).
				Grow(1).SingleLine().Ellipsis("…")
			if n := len(g.Tasks); n > 0 {
				ui.Text(c, itoa(g.Done())+"/"+itoa(n)).FontSize(theme.Caption - 0.5).TextColor(t.Faint).FontFeatures("tnum").
					Label(goal.Progress(cat, g))
			}
		})
		if !open {
			return
		}
		for _, r := range g.TaskRows() {
			taskRow(c.Key(r.Task.ID), t, cat, g, r, props)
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

// taskRow is a branch of a goal: its mark and title over what it is doing,
// or what it came to; branches of branches sit further in.
func taskRow(c *ui.Context, t theme.Tokens, cat copy.Catalog, g runtime.GoalSummary, r runtime.TaskRow, props Props) {
	task := r.Task
	line := task.Activity
	if task.Status == domain.GoalTaskNeedsYou || task.Status == domain.GoalTaskFailed {
		line = cat.Text(goal.TaskWord(task.Status))
		if task.Activity != "" {
			line += " · " + task.Activity
		}
	}
	if task.Status.Settled() {
		line = ""
	}
	inset := float32(30 + 14*min(r.Depth, 3))
	e := row(c, t, false).Height(pick(line != "", float32(44), 30)).PaddingStart(inset).AlignItems(ui.Start).Label(task.Title).
		OnClick(func() { props.Navigate(goal.Path(g)) }).Transition(kit.Enter)
	if task.Outcome != "" {
		e.Tooltip(task.Outcome)
	}
	e.Children(func() {
		ui.Box(c).Margin(pick(line != "", float32(7), 8), 0, 0, 0).Children(func() { goal.TaskMark(c, t, task.Status) })
		ui.Column(c).Grow(1).Gap(1).Justify(ui.Center).FillHeight().Children(func() {
			strong := task.Status == domain.GoalTaskNeedsYou || task.Status == domain.GoalTaskFailed
			muted := task.Status.Settled()
			ui.Text(c, task.Title).FontSize(theme.Body - 0.5).FontWeight(pick(strong, 500, 400)).
				TextColor(pick(strong, t.Text, pick(muted, t.Faint, t.Muted))).SingleLine().Ellipsis("…")
			if line != "" {
				ui.Text(c, line).FontSize(theme.Caption).TextColor(pick(strong, t.Muted, t.Faint)).SingleLine().Ellipsis("…")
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
