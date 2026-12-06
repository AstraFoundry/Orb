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
	"orb.local/desktop/ui/shared/copy"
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
			stage(c, t, store, cat, props)
			captions.Render(c, t, cat, &st.Captions, captions.Props{
				Turns: s.Conversation, Partial: s.Voice.Partial, MaxWidth: 640,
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

// stage is the Orb and a line under it saying what it is doing.
func stage(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, props Props) {
	s := store.State
	moons := Moons(s)
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(2).Children(func() {
		orb.Figure(c, t, orb.Props{
			Size:   168,
			Phase:  s.Voice.Phase,
			Levels: store.Orb.Levels,
			Moons:  moons,
			Label:  cat.Text(copy.OrbToggleListen),
			OnToggle: func() {
				store.Orb.Listen(s.Voice.Phase == domain.VoiceOff || s.Voice.Phase == "")
			},
			OnMoon: func(key string) { props.OpenSession(domain.SessionID(key)) },
		})
		hint := phaseLine(cat, s)
		ui.Text(c.Key(hint), hint).FontSize(theme.Body).TextColor(t.Muted).Height(20).
			Transition(ui.ElementTransition{Duration: 220 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, Y: 4}, Exit: &ui.Motion{Opacity: 0}})
	})
}

// phaseLine says what Orb is doing, or invites the first word.
func phaseLine(cat copy.Catalog, s runtimeState) string {
	switch s.Voice.Phase {
	case domain.VoiceOff, "":
		if s.Voice.Problem != "" {
			return s.Voice.Problem
		}
		return cat.Text(copy.StageAsleep)
	case domain.VoiceStarting:
		return cat.Text(copy.PhaseStarting)
	case domain.VoiceThinking:
		return cat.Text(copy.PhaseThinking)
	case domain.VoiceHearing:
		return cat.Text(copy.PhaseHearing)
	case domain.VoiceSpeaking:
		return cat.Text(copy.PhaseSpeaking)
	}
	if len(s.Conversation) == 0 {
		return greeting(cat)
	}
	return cat.Text(copy.PhaseListening)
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
			Initial: agent.Mark(ss.AgentID),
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
