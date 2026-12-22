// Package home is Orb's main page: the stage, where the Orb rests large with
// the moons of the goals it works toward, the conversation as captions under
// it, the composer, and the feed beside them. The window draws the Orb itself
// (it flies to the top right on other pages); the page keeps its place.
package home

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/application"
	"orb.local/core/domain"
	"orb.local/core/task"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/board"
	"orb.local/desktop/ui/widgets/captions"
	"orb.local/desktop/ui/widgets/composer"
	"orb.local/desktop/ui/widgets/orb"
)

// OrbSize is the Orb's size on the stage.
const OrbSize = 176

// State is the page's own state.
type State struct {
	Captions      captions.State
	Composer      composer.State
	savedComposer *composer.State
	// Slot is where the stage kept room for the Orb in the last frame, in
	// window coordinates; empty until Home has been laid out.
	Slot  ui.Rect
	hover string
	// Cards keeps what the user is doing in plugin cards on the board.
	Cards board.Cards
}

// OrbProps are the Orb's props as the stage shows it: its moons, the moon
// under the pointer, and listening on a click. The window sets its size.
func OrbProps(store *runtime.Store, st *State, props Props) orb.Props {
	s := store.State
	ms := moons(store)
	return orb.Props{
		Size:     OrbSize,
		Phase:    s.Voice.Phase,
		Levels:   store.Orb.Levels,
		Style:    store.OrbStyle(),
		Presence: s.Presence,
		Moons:    moonsOf(ms),
		Hover:    &st.hover,
		Label:    store.Copy().Text(copy.OrbToggleListen),
		OnToggle: func() {
			store.ToggleVoice(s.Voice.Phase == domain.VoiceOff || s.Voice.Phase == "")
		},
		OnMoon: func(key string) {
			for _, m := range ms {
				if m.Key == key {
					props.Navigate(goal.Path(m.goal))
					if store.OnCardFocus != nil && m.cardID != "" {
						store.OnCardFocus(m.goal.ID, m.cardID)
					}
				}
			}
		},
	}
}

// Props wire the page to navigation.
type Props struct {
	Navigate func(path string)
	// Hints shows voice and typing shortcuts while ⌘ is held.
	Hints bool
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
			if st.savedComposer == nil && store.FeedProposal == nil && len(s.Conversation) == 0 && s.Voice.Partial == "" {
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
					case domain.ActionRanSkill, domain.ActionLearnedSkill, domain.ActionBorrowed:
						props.Navigate("/plugins")
					}
				},
			})
			// First reply removes the suggestions above. Keep the whole composer subtree keyed.
			ui.Column(c.Key("composer-row")).FillWidth().AlignItems(ui.Center).PaddingX(theme.Gutter).Padding(0, theme.Gutter, 22, theme.Gutter).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(640).Gap(theme.GapRelated).Children(func() {
					feedReview(c, t, store, st)
					composer.Render(c, t, cat, &st.Composer, composer.Props{
						Phase:       s.Voice.Phase,
						Placeholder: cat.Text(copy.ComposerHint),
						OnCompose:   store.ComposeInstruction,
						OnSend:      func(text string) { st.CancelFeedEdit(); store.Orb.Say(text) },
						OnStop:      store.Orb.Interrupt,
						Hints:       props.Hints,
					})
				})
			})
		})
		// The rail is the board behind Orb's reply, or the work running now;
		// with neither, Home has none (ADR 027).
		if mode, items := board.Content(store); board.Shown(store, mode) {
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			board.Render(c, t, store, mode, items, board.Props{Navigate: props.Navigate, Cards: &st.Cards})
		}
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
			if s.Voice.Phase == domain.VoiceListening && st.hover == "" && store.Guard != nil {
				guard := store.Guard.Status()
				key := copy.Key("")
				switch {
				case guard.Problem == application.GuardLoad || guard.Problem == application.GuardModel:
					key = copy.GuardCheck
				case guard.Preparing:
					key = copy.GuardPreparing
				case guard.Awakened:
					key = copy.GuardReady
				case guard.Wake:
					key = copy.GuardPrompt
				}
				if key != "" {
					ui.Text(c, cat.Text(key)).FontSize(theme.Body).TextColor(t.Muted)
					return
				}
			}
			if props.Hints && !store.ShortcutUnavailable && s.Voice.Problem == "" && st.hover == "" {
				kit.Keys(c, "⌥", "Space")
				return
			}
			statusLine(c, t, cat, s, goals, moons(store), st.hover, props, st.savedComposer != nil || store.FeedProposal != nil)
		})
	})
}

var fade = ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Opacity: 0}, Exit: &ui.Motion{Opacity: 0}, ExitDuration: 100 * time.Millisecond}

func statusLine(c *ui.Context, t theme.Tokens, cat copy.Catalog, s runtimeState, goals []runtime.GoalSummary, ms []moon, hover string, props Props, editingFeed bool) {
	if hover != "" {
		for _, m := range ms {
			if m.Key != hover {
				continue
			}
			g := m.goal
			ui.Row(c.Key("hover" + hover)).Gap(8).AlignItems(ui.Center).Transition(fade).Children(func() {
				goal.Mark(c, t, g)
				if m.Mark.SVG != nil {
					ui.Text(c, m.Label).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine()
					ui.Text(c, "·").FontSize(theme.Body).TextColor(t.Faint)
				}
				ui.Text(c, g.Title).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().MaxWidth(320).Ellipsis("…")
				line := m.branch
				if line == "" {
					line = goal.Now(cat, g)
				}
				if line != "" {
					ui.Text(c, line).FontSize(theme.Body).TextColor(t.Muted).SingleLine().MaxWidth(280).Ellipsis("…")
				}
			})
			return
		}
	}
	if s.Voice.Problem == "" && (s.Voice.Phase == domain.VoiceListening || s.Voice.Phase == domain.VoiceOff || s.Voice.Phase == "") {
		if line := ReceiptLine(cat, s, true); line != "" {
			ui.Text(c.Key("receipt"), line).FontSize(theme.Body).TextColor(t.Muted).SingleLine().Ellipsis("…")
			return
		}
	}
	switch s.Voice.Phase {
	case domain.VoiceOff, "":
		if editingFeed && s.Voice.Problem == "" {
			return
		}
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
	if s.Voice.Phase == domain.VoiceListening && len(s.Conversation) == 0 {
		if editingFeed {
			return
		}
		ui.Text(c.Key("listen-hint"), cat.Text(copy.StageListenHint)).FontSize(theme.Body).TextColor(t.Muted)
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

// moon is one of the Orb's moons and the goal it opens.
type moon struct {
	orb.Moon
	goal   runtime.GoalSummary
	branch string
	cardID domain.GoalTaskID
}

// moons are the hands at work around the Orb: one moon per agent with a
// branch running or waiting on the user, wearing its mark, its badge saying
// whether it waits; then goals that finished unread. At most seven. Clicking
// a moon opens the goal; the user still talks only to Orb.
func moons(store *runtime.Store) []moon {
	var out []moon
	seen := map[domain.AgentID]int{}
	for _, g := range store.Goals() {
		for _, task := range g.Tasks {
			running := task.Status == domain.GoalTaskRunning
			waiting := task.Status == domain.GoalTaskNeedsYou
			if task.AgentID == "" || !running && !waiting {
				continue
			}
			if i, ok := seen[task.AgentID]; ok {
				// One moon per agent; a waiting branch wins.
				if waiting && !out[i].Waiting {
					out[i].Waiting, out[i].Working, out[i].goal, out[i].branch, out[i].cardID = true, false, g, task.Title, task.ID
				}
				continue
			}
			seen[task.AgentID] = len(out)
			out = append(out, moon{
				Moon: orb.Moon{Key: "agent:" + string(task.AgentID), Mark: agent.Mark(task.AgentID),
					Label: agent.Name(store.State.Agents, task.AgentID), Working: running && !waiting, Waiting: waiting},
				goal: g, branch: task.Title, cardID: task.ID,
			})
		}
	}
	for _, g := range store.Goals() {
		if !g.Working() && g.Attention() > 1 && g.Unread() > 0 {
			out = append(out, moon{Moon: orb.Moon{Key: g.Key, Label: g.Title, Done: true}, goal: g})
		}
	}
	if len(out) > 7 {
		out = out[:7]
	}
	return out
}

func moonsOf(ms []moon) []orb.Moon {
	out := make([]orb.Moon, len(ms))
	for i, m := range ms {
		out[i] = m.Moon
	}
	return out
}

type runtimeState = application.State

// Prompts returns the starter prompts shown while the conversation is empty:
// the configured list when non-empty, or the three localized defaults.
func Prompts(s application.Settings, cat copy.Catalog) []string {
	if list := application.NormalizeSuggestions(s.Suggestions); len(list) > 0 {
		return list
	}
	return []string{cat.Text(copy.Suggest1), cat.Text(copy.Suggest2), cat.Text(copy.Suggest3)}
}

// suggestions offer starter things to say while the conversation is empty;
// choosing one says it.
func suggestions(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog) {
	items := Prompts(store.State.Settings, cat)
	ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(2).Padding(36, theme.Gutter, 0, theme.Gutter).Children(func() {
		for i, text := range items {
			text := text
			e := ui.ButtonBase(c.Key("suggest-" + strconv.Itoa(i))).Height(28).PaddingX(4).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				OnClick(func() { store.Orb.Say(text) })
			color := t.Muted
			if e.Hovered() {
				color = t.Text
			}
			e.TextColor(color)
			if e.Pressed() {
				e.Scale(0.98, 0.98)
			}
			e.Transition(kit.Enter)
			e.Children(func() { ui.Text(c, "“"+text+"”").FontSize(theme.Body + 1) })
		}
	})
}

// Use the task receipt projected by orbd. A planning state alone does
// not prove a worker started. Agents come from gateway session events.
// ReceiptLine reports progress for a foreground task across routes.
func ReceiptLine(cat copy.Catalog, s application.State, onHome bool) string {
	for _, t := range s.Tasks {
		if t.Origin != task.FromVoice && t.Origin != task.FromTyped {
			continue
		}
		delivered := len(s.Conversation) > 0 && t.ID != "" && s.Conversation[len(s.Conversation)-1].ResultTaskID == string(t.ID)
		if delivered && !onHome {
			continue
		}
		if t.State.Terminal() && !delivered && (t.Notified || t.Heard || time.Since(t.UpdatedAt) > time.Minute) {
			continue
		}
		key := copy.TaskAwaitReply
		switch t.State {
		case task.Queued:
			key = copy.TaskQueued
		case task.Completed:
			key = copy.TaskPreparingReply
			if delivered {
				key = copy.TaskDone
			}
		case task.Cancelled:
			key = copy.TaskCancelled
		case task.Failed:
			key = copy.TaskFailed
		}
		if t.Permission != nil || t.Input != nil {
			key = copy.TaskNeedsYou
		}
		if len(t.Agents) > 0 {
			name := t.Agents[0]
			if a, ok := agent.Find(s.Agents, domain.AgentID(name)); ok && a.Name != "" {
				name = a.Name
			}
			line := name + " · " + cat.Text(key)
			if key == copy.TaskAwaitReply && !t.CreatedAt.IsZero() {
				line += " · " + cat.Format(copy.TaskElapsed, max(0, int(time.Since(t.CreatedAt).Seconds())))
			}
			return line
		}
		return cat.Text(key)
	}
	return ""
}
