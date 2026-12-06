// Package home is Orb's main page: the Orb with the moons of the sessions it
// drives, the conversation as captions under it, the composer, and the feed
// beside them.
package home

import (
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/session"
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

// State is the page's own state.
type State struct {
	Captions captions.State
	Composer composer.State
	hover    string
}

// Props wire the page to navigation.
type Props struct {
	OpenSession func(id domain.SessionID)
	Navigate    func(path string)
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
				Mark: func(ref string) (icons.Mark, bool) {
					for _, ss := range s.Sessions {
						if string(ss.ID) == ref {
							return agent.Mark(ss.AgentID), true
						}
					}
					return icons.Mark{}, false
				},
				OnRef: func(kind domain.ActionKind, ref string) {
					switch kind {
					case domain.ActionOpenedSession, domain.ActionPromptedSession, domain.ActionCancelledSession, domain.ActionAnsweredPermission:
						props.OpenSession(domain.SessionID(ref))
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
		feed.Render(c, t, store, feed.Props{OpenSession: props.OpenSession})
	})
}

// stage is the Orb, and under it one line that says what matters now: the
// moon under the pointer, what Orb is doing, or how the agents stand.
func stage(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props) {
	s := store.State
	moons := Moons(s)
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		orb.Figure(c, t, orb.Props{
			Size:   176,
			Phase:  s.Voice.Phase,
			Levels: store.Orb.Levels,
			Moons:  moons,
			Hover:  &st.hover,
			Label:  cat.Text(copy.OrbToggleListen),
			OnToggle: func() {
				store.Orb.Listen(s.Voice.Phase == domain.VoiceOff || s.Voice.Phase == "")
			},
			OnMoon: func(key string) { props.OpenSession(domain.SessionID(key)) },
		})
		ui.Row(c).Height(24).AlignItems(ui.Center).Children(func() {
			statusLine(c, t, cat, s, st.hover, props)
		})
	})
}

var fade = ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, Y: 3}, Exit: &ui.Motion{Opacity: 0}, ExitDuration: 100 * time.Millisecond}

func statusLine(c *ui.Context, t theme.Tokens, cat copy.Catalog, s runtimeState, hover string, props Props) {
	if hover != "" {
		for _, ss := range s.Sessions {
			if string(ss.ID) != hover {
				continue
			}
			ui.Row(c.Key("hover" + hover)).Gap(8).AlignItems(ui.Center).Transition(fade).Children(func() {
				agent.Mark(ss.AgentID).Element(c, 15, t.Text)
				ui.Text(c, ss.Title).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().MaxWidth(320).Ellipsis("…")
				if a := session.Activity(ss); a != "" {
					ui.Text(c, a).FontSize(theme.Body).TextColor(t.Muted).SingleLine().MaxWidth(320).Ellipsis("…")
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
	parts := summary(s)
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
				OnClick(func() { props.OpenSession(part.first) })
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
	first domain.SessionID
	color func(theme.Tokens) ui.Color
}

// summary counts the sessions by what they need, most urgent first; each
// part opens its most recent session.
func summary(s runtimeState) []summaryPart {
	parts := []summaryPart{
		{key: copy.SumWaiting, color: func(t theme.Tokens) ui.Color { return t.Warning }},
		{key: copy.SumFailed, color: func(t theme.Tokens) ui.Color { return t.Danger }},
		{key: copy.SumWorking, color: func(t theme.Tokens) ui.Color { return t.Text }},
		{key: copy.SumDone, color: func(t theme.Tokens) ui.Color { return t.Success }},
	}
	for _, ss := range session.ByAttention(s.Sessions) {
		i := -1
		switch {
		case ss.Status == domain.SessionWaiting:
			i = 0
		case ss.Status == domain.SessionFailed && ss.Unread > 0:
			i = 1
		case ss.Status == domain.SessionWorking || ss.Status == domain.SessionStarting:
			i = 2
		case ss.Status == domain.SessionIdle && ss.Unread > 0:
			i = 3
		}
		if i < 0 {
			continue
		}
		if parts[i].n == 0 {
			parts[i].first = ss.ID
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

// Moons are the live and unread sessions, one moon each, at most seven.
func Moons(s runtimeState) []orb.Moon {
	var moons []orb.Moon
	for _, ss := range s.Sessions {
		live := ss.Status.Live()
		if !live && ss.Unread == 0 && ss.Status != domain.SessionFailed {
			continue
		}
		moons = append(moons, orb.Moon{
			Key:     string(ss.ID),
			Mark:    agent.Mark(ss.AgentID),
			Label:   agent.Name(s.Agents, ss.AgentID) + " · " + ss.Title,
			Working: ss.Status == domain.SessionWorking || ss.Status == domain.SessionStarting,
			Waiting: ss.Status == domain.SessionWaiting || ss.Status == domain.SessionFailed,
			Done:    ss.Status == domain.SessionIdle && ss.Unread > 0,
		})
		if len(moons) == 7 {
			break
		}
	}
	return moons
}

type runtimeState = application.State

// suggestions offer three first things to say while the conversation is
// empty; choosing one says it.
func suggestions(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(36, theme.Gutter, 0, theme.Gutter).Children(func() {
		for i, k := range []copy.Key{copy.Suggest1, copy.Suggest2, copy.Suggest3} {
			text := cat.Text(k)
			e := ui.ButtonBase(c.Key(k)).Height(36).PaddingX(16).Radius(18).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Background(t.FlatFace).OnClick(func() { store.Orb.Say(text) })
			if e.Hovered() {
				e.Background(t.FlatHover)
			}
			if e.Pressed() {
				e.Scale(0.98, 0.98)
			}
			e.Transition(ui.ElementTransition{Animation: &ui.Animation{Duration: 380 * time.Millisecond, Ease: theme.EaseSpring, Delay: time.Duration(120+i*70) * time.Millisecond},
				Enter: &ui.Motion{Y: 6, Opacity: 0}, Exit: &ui.Motion{Opacity: 0, Collapse: true}})
			e.Children(func() { ui.Text(c, text).FontSize(theme.Body + 1).TextColor(t.Text) })
		}
	})
}
