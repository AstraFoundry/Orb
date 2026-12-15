// Package sidebar is the window's flat left column: one row per section.
// Orb itself, then its two streams: the Feed of posts Orb wrote for the user,
// and the Goals Orb works toward, then Triggers. At its foot is the account:
// the avatar opens one menu with the account and the rarely visited pages,
// Models, Plugins and Settings (ADR 025). What Orb remembers has no page: it is
// Orb's own. Every row goes to a page; none folds, expands or repeats a
// list some page already shows. Below the sections sit the pages running
// plugins asked a row for (ADR 031), in their order, with no shortcut.
package sidebar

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

// Props wire the sidebar to navigation.
type Props struct {
	Path     string
	Navigate func(path string)
	// Hints shows each row's shortcut, ⌘1 to ⌘7, while ⌘ is held, in place
	// of what the row says at its end.
	Hints bool
}

// Render draws the sidebar.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, props Props) ui.Element {
	cat := store.Copy()
	state := store.State
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)

	return ui.Column(c).Width(theme.SidebarWidth).FillHeight().Background(t.Sidebar).Children(func() {
		ui.Box(c).Height(top).FillWidth().DragWindow()
		ui.Column(c).PaddingX(10).Gap(2).Children(func() {
			home(c, t, store, cat, props)
			stream(c, t, icons.Newspaper, cat.Text(copy.NavFeed), "/feed", "2", store.FeedBadge(), cat.Format(copy.Key("reader.unread"), store.FeedBadge()), props)
			stream(c, t, icons.Target, cat.Text(copy.NavGoals), "/goals", "3", store.GoalsBadge(), cat.Format(copy.GoalsWaitingN, store.GoalsBadge()), props)
			nav(c, t, icons.Zap, cat.Text(copy.NavTriggers), "/triggers", "4", props, enabledTriggers(state.Triggers))
			if pages := store.SidebarPages(); len(pages) > 0 {
				ui.Box(c).Height(theme.GapRelated)
				for _, v := range pages {
					path := runtime.PagePath(v)
					nav(c.Key(path), t, plugin.Icon(v.Icon, icons.Puzzle), v.Title, path, "", props, "")
				}
			}
		})
		ui.Box(c).Grow(1)
		// The foot is the account; the pages a user visits rarely live in
		// its menu (ADR 025).
		ui.Column(c).PaddingX(10).PaddingY(10).Children(func() {
			listen(c, t, store, cat)
			account(c, t, store, cat, props)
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
		if n := store.HomeBadge(); n > 0 {
			ui.Text(c, itoa(n)).FontSize(theme.Caption).TextColor(t.Text).Tooltip(cat.Text("work.actions"))
		}
		if props.Hints {
			kit.Keys(c, "⌘", "1")
		} else {
			ui.Text(c, cat.Text(phaseKey(phase))).FontSize(theme.Caption).TextColor(t.Faint).SingleLine()
		}
	})
}

// stream is the row of the Feed or the Goals: what in it waits on the
// user, counted beside a warning dot.
func stream(c *ui.Context, t theme.Tokens, icon *ui.SVG, label, path, key string, waiting int, tip string, props Props) {
	selected := strings.HasPrefix(props.Path, path)
	e := row(c, t, selected).Label(label).OnClick(func() { props.Navigate(path) })
	if waiting > 0 {
		e.Tooltip(tip)
	}
	e.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(pick(selected, t.Text, t.Muted))
		ui.Text(c, label).FontSize(theme.Body).TextColor(pick(selected, t.Text, t.Muted)).Grow(1)
		if props.Hints {
			kit.Keys(c, "⌘", key)
		} else if waiting > 0 {
			ui.Row(c.Key("badge")).Gap(5).AlignItems(ui.Center).Transition(kit.Enter).Children(func() {
				kit.Dot(c, t.Warning, 6)
				ui.Text(c, itoa(waiting)).FontSize(theme.Caption).FontWeight(600).TextColor(t.Text).FontFeatures("tnum")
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

func nav(c *ui.Context, t theme.Tokens, icon *ui.SVG, label, path, key string, props Props, badge string) {
	selected := strings.HasPrefix(props.Path, path)
	row(c, t, selected).Label(label).OnClick(func() { props.Navigate(path) }).Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(pick(selected, t.Text, t.Muted))
		ui.Text(c, label).FontSize(theme.Body).TextColor(pick(selected, t.Text, t.Muted)).Grow(1)
		if props.Hints && key != "" {
			kit.Keys(c, "⌘", key)
		} else if badge != "" && !props.Hints {
			ui.Text(c, badge).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		}
	})
}

// Keep the action and the global chord visible even when Home is hidden.
// Reuse Sunbeam keycaps as in the composer, without requiring a modifier.
func listen(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	phase := store.State.Voice.Phase
	active := phase != domain.VoiceOff && phase != ""
	label := cat.Text(copy.TalkAnywhere)
	if store.ShortcutUnavailable {
		label = cat.Text(copy.TalkHere)
	}
	if active {
		label = cat.Text(copy.MenuMute)
	}
	button := row(c, t, false).Label(label).OnClick(func() { store.ToggleVoice(!active) })
	if !store.ShortcutUnavailable {
		button.Tooltip(cat.Text(copy.TalkShortcut)).Description(cat.Text(copy.TalkShortcut))
	} else if !active {
		button.Tooltip(cat.Text(copy.TalkUnavailable))
	}
	button.Children(func() {
		ui.Icon(c, pick(active, icons.MicOff, icons.Mic)).Size(16, 16).TextColor(t.Text)
		ui.Text(c, label).FontSize(theme.Body).TextColor(t.Text).Grow(1)
		if !store.ShortcutUnavailable {
			kit.Keys(c, "Option", "Space")
		}
	})
}
