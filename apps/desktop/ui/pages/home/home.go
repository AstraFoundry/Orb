// Package home is Orb's main page: the stage, where the Orb rests large with
// the moons of the goals it works toward, the conversation as captions under
// it, the composer, and the feed beside them. The window draws the Orb itself
// (it flies to the top right on other pages); the page keeps its place.
package home

import (
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/captions"
	"orb.local/desktop/ui/widgets/composer"
	"orb.local/desktop/ui/widgets/feed"
	"orb.local/desktop/ui/widgets/orb"
)

// OrbSize is the Orb's size on the stage.
const OrbSize = 176

// State is the page's own state.
type State struct {
	Captions captions.State
	Composer composer.State
	// Slot is where the stage kept room for the Orb in the last frame, in
	// window coordinates; empty until Home has been laid out.
	Slot  ui.Rect
	hover string
}

// OrbProps are the Orb's props as the stage shows it: its moons, the moon
// under the pointer, and listening on a click. The window sets its size.
func OrbProps(store *runtime.Store, st *State, props Props) orb.Props {
	s := store.State
	goals := store.Goals()
	return orb.Props{
		Size:   OrbSize,
		Phase:  s.Voice.Phase,
		Levels: store.Orb.Levels,
		Moons:  Moons(goals),
		Hover:  &st.hover,
		Label:  store.Copy().Text(copy.OrbToggleListen),
		OnToggle: func() {
			store.Orb.Listen(s.Voice.Phase == domain.VoiceOff || s.Voice.Phase == "")
		},
		OnMoon: func(key string) {
			for _, g := range goals {
				if g.Key == key {
					props.Navigate(goal.Path(g))
				}
			}
		},
	}
}

// Props wire the page to navigation.
type Props struct {
	Navigate func(path string)
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props) {
	cat := store.Copy()
	s := store.State
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Grow(1).FillHeight().Children(func() {
			bar := c.TitleBar()
			ui.Box(c).Height(max(bar.Height, theme.TitleBar)).FillWidth().DragWindow()
			stage(c, t, store, cat, st, props)
			if len(s.Conversation) == 0 && s.Voice.Partial == "" {
				suggestions(c, t, store, cat)
			}
			captions.Render(c, t, cat, &st.Captions, captions.Props{
				Turns: s.Conversation, Partial: s.Voice.Partial, MaxWidth: 680,
				Mark: func(string) (icons.Mark, bool) { return icons.Mark{}, false },
				OnRef: func(kind domain.ActionKind, ref string) {
					switch kind {
					case domain.ActionOpenedSession, domain.ActionPromptedSession, domain.ActionCancelledSession, domain.ActionAnsweredPermission:
						// Orb's work on a branch: show the goal it serves.
						if g, _, ok := store.GoalOfSession(domain.SessionID(ref)); ok {
							props.Navigate(goal.Path(g))
						}
					case domain.ActionCreatedTrigger:
						props.Navigate("/triggers")
					case domain.ActionRanSkill, domain.ActionLearnedSkill:
						props.Navigate("/skills")
					case domain.ActionRemembered, domain.ActionBorrowed:
						props.Navigate("/memory")
					}
				},
			})
			ui.Column(c).FillWidth().AlignItems(ui.Center).PaddingX(theme.Gutter).Padding(0, theme.Gutter, 22, theme.Gutter).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(640).Children(func() {
					composer.Render(c, t, cat, &st.Composer, composer.Props{
						Phase:       s.Voice.Phase,
						Placeholder: cat.Text(copy.ComposerHint),
						OnSend:      store.Orb.Say,
						OnListen:    store.Orb.Listen,
						OnStop:      store.Orb.Interrupt,
					})
				})
			})
		})
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		feed.Render(c, t, store, feed.Props{Navigate: props.Navigate})
	})
}

// stage is the Orb, and under it one line that says what matters now: the
// moon under the pointer, what Orb is doing, or how the goals stand.
func stage(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props) {
	s := store.State
	goals := store.Goals()
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		// The window draws the Orb over this slot (see OrbProps).
		slot := ui.Box(c).Size(OrbSize*1.9, OrbSize*1.32).AccessHidden(true)
		st.Slot = slot.LayoutBounds()
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			statusLine(c, t, cat, s, goals, st.hover, props)
		})
	})
}

var fade = ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, Y: 3}, Exit: &ui.Motion{Opacity: 0}, ExitDuration: 100 * time.Millisecond}

func statusLine(c *ui.Context, t theme.Tokens, cat copy.Catalog, s runtimeState, goals []runtime.GoalSummary, hover string, props Props) {
	if hover != "" {
		for _, g := range goals {
			if g.Key != hover {
				continue
			}
			ui.Row(c.Key("hover" + hover)).Gap(8).AlignItems(ui.Center).Transition(fade).Children(func() {
				goal.Mark(c, t, g)
				ui.Text(c, g.Title).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().MaxWidth(320).Ellipsis("…")
				if p := goal.Now(cat, g); p != "" {
					ui.Text(c, p).FontSize(theme.Body).TextColor(t.Muted).SingleLine().MaxWidth(320).Ellipsis("…")
				}
			})
			return
		}
	}
	switch s.Voice.Phase {
	case domain.VoiceOff, "":
		text := cat.Text(copy.StageAsleep)
		if s.Voice.Problem != "" {
			text = s.Voice.Problem
		}
		ui.Text(c.Key("off"), text).FontSize(theme.Body).TextColor(t.Muted).Transition(fade)
		return
	case domain.VoiceStarting:
		ui.Text(c.Key("starting"), cat.Text(copy.PhaseStarting)).FontSize(theme.Body).TextColor(t.Muted).Transition(fade)
		return
	case domain.VoiceThinking:
		ui.Text(c.Key("thinking"), cat.Text(copy.PhaseThinking)).FontSize(theme.Body).TextColor(t.Muted).Transition(fade)
		return
	}
	parts := summary(goals)
	if len(parts) == 0 {
		if len(s.Conversation) == 0 {
			ui.Text(c.Key("greet"), greeting(cat)).FontSize(theme.Body).TextColor(t.Muted).Transition(fade)
		}
		return
	}
	ui.Row(c.Key("summary")).Gap(4).AlignItems(ui.Center).Transition(fade).Children(func() {
		for _, part := range parts {
			part := part
			e := ui.ButtonBase(c.Key(part.key)).Height(24).PaddingX(8).Gap(6).Radius(12).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				OnClick(func() { props.Navigate(part.path) })
			if e.Hovered() {
				e.Background(t.FlatFace)
			}
			e.Children(func() {
				kit.Dot(c, part.color(t), 6)
				ui.Text(c, cat.Format(part.key, part.n)).FontSize(theme.Body).TextColor(t.Text).FontFeatures("tnum")
			})
		}
	})
}

type summaryPart struct {
	key   copy.Key
	n     int
	path  string
	color func(theme.Tokens) ui.Color
}

// summary counts the goals by what they need, most urgent first; each part
// opens its most urgent goal.
func summary(goals []runtime.GoalSummary) []summaryPart {
	parts := []summaryPart{
		{key: copy.SumWaiting, color: func(t theme.Tokens) ui.Color { return t.Warning }},
		{key: copy.SumFailed, color: func(t theme.Tokens) ui.Color { return t.Danger }},
		{key: copy.SumWorking, color: func(t theme.Tokens) ui.Color { return t.Text }},
		{key: copy.SumDone, color: func(t theme.Tokens) ui.Color { return t.Success }},
	}
	for _, g := range goals {
		i := g.Attention()
		if i > 3 {
			continue
		}
		if parts[i].n == 0 {
			parts[i].path = goal.Path(g)
		}
		parts[i].n++
	}
	var out []summaryPart
	for _, p := range parts {
		if p.n > 0 {
			out = append(out, p)
		}
	}
	return out
}

func greeting(cat copy.Catalog) string {
	h := time.Now().Hour()
	switch {
	case h < 12:
		return cat.Text(copy.GreetingMorning)
	case h < 18:
		return cat.Text(copy.GreetingDay)
	}
	return cat.Text(copy.GreetingEvening)
}

// Moons are the goals that are live or unread, one moon each, at most seven.
func Moons(goals []runtime.GoalSummary) []orb.Moon {
	var moons []orb.Moon
	for _, g := range goals {
		if m, ok := GoalMoon(g); ok {
			moons = append(moons, m)
		}
		if len(moons) == 7 {
			break
		}
	}
	return moons
}

// GoalMoon is a goal's moon; false for a goal that is settled and read.
func GoalMoon(g runtime.GoalSummary) (orb.Moon, bool) {
	waiting := g.Attention() <= 1
	working := g.Working()
	done := !waiting && !working && g.Unread() > 0
	if !waiting && !working && !done {
		return orb.Moon{}, false
	}
	return orb.Moon{Key: g.Key, Label: g.Title, Working: working && !waiting, Waiting: waiting, Done: done}, true
}

type runtimeState = application.State

// suggestions offer three first things to say while the conversation is
// empty; choosing one says it.
func suggestions(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(2).Padding(36, theme.Gutter, 0, theme.Gutter).Children(func() {
		for i, k := range []copy.Key{copy.Suggest1, copy.Suggest2, copy.Suggest3} {
			text := cat.Text(k)
			e := ui.ButtonBase(c.Key(k)).Height(28).PaddingX(4).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				OnClick(func() { store.Orb.Say(text) })
			color := t.Muted
			if e.Hovered() {
				color = t.Text
			}
			e.TextColor(color)
			if e.Pressed() {
				e.Scale(0.98, 0.98)
			}
			e.Transition(ui.ElementTransition{Animation: &ui.Animation{Duration: 380 * time.Millisecond, Ease: theme.EaseSpring, Delay: time.Duration(120+i*70) * time.Millisecond},
				Enter: &ui.Motion{Y: 6, Opacity: 0}, Exit: &ui.Motion{Opacity: 0, Collapse: true}})
			e.Children(func() { ui.Text(c, "“"+text+"”").FontSize(theme.Body + 1) })
		}
	})
}
