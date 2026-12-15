// Package board is Home's right rail: the board behind what Orb just said
// (ADR 027). Orb's reply gives the conclusion; the board shows the goals and
// posts that reply talks about. With none, it shows the work running now.
// With neither, Home has no rail. It never lists the Feed: the Feed is its
// own page, and what waits on the user is counted by the sidebar. Under
// them sit the cards running plugins put on Home (ADR 031), at a glance;
// with no reply board and no running work, the cards are the rail.
package board

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/entities/plugin"
	"orb.local/desktop/ui/entities/post"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Props wire the board to navigation.
type Props struct {
	Navigate func(path string)
	// Cards keeps what the user is doing in plugin cards between frames.
	Cards *Cards
}

// Cards is the state of the plugin cards on Home, one per card.
type Cards struct {
	views            map[string]*plugin.ViewState
	history, legacy  bool
	selected, search string
	markdown         string
}

func (cs *Cards) state(key string) *plugin.ViewState {
	if cs.views == nil {
		cs.views = map[string]*plugin.ViewState{}
	}
	vs, ok := cs.views[key]
	if !ok {
		vs = &plugin.ViewState{}
		cs.views[key] = vs
	}
	return vs
}

// Shown reports whether Home has a rail: a board to show, or plugin cards.
func Shown(store *runtime.Store, mode Mode) bool {
	return mode != None || len(store.Views(domain.SlotHomeBoard)) > 0 || store.HomeBadge() > 0 || len(store.Actions.Results) > 0 || len(store.Actions.Legacy) > 0 || store.ActionsStatus.Stale
}

// Mode is what the board shows.
type Mode int

const (
	// None leaves Home without a rail.
	None Mode = iota
	// Mentioned shows what Orb's latest reply talks about.
	Mentioned
	// Running shows the branches at work.
	Running
)

// Item is one card: a goal or a post.
type Item struct {
	Goal runtime.GoalSummary
	Post runtime.SurfaceSummary
}

// Content decides what the board shows. Call it on the main thread.
func Content(store *runtime.Store) (Mode, []Item) {
	if items := mentioned(store); len(items) > 0 {
		return Mentioned, items
	}
	var running []Item
	for _, g := range store.Goals() {
		if g.Working() {
			running = append(running, Item{Goal: g})
		}
	}
	if len(running) > 0 {
		return Running, running
	}
	return None, nil
}

// mentioned are the goals and posts Orb's latest reply references, in the
// order it named them, at most four.
func mentioned(store *runtime.Store) []Item {
	turns := store.State.Conversation
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Speaker != domain.SpeakerOrb {
			continue
		}
		var out []Item
		for _, a := range t.Actions {
			if a.Kind != domain.ActionReferenced || len(out) == 4 {
				continue
			}
			kind, id, _ := strings.Cut(a.Ref, ":")
			switch kind {
			case "goal":
				if g, ok := store.Goal(domain.GoalID(id)); ok {
					out = append(out, Item{Goal: g})
				}
			case "post":
				if d, ok := store.Detail(runtime.PostTarget(id)); ok {
					out = append(out, Item{Post: d.SurfaceSummary})
				}
			}
		}
		return out
	}
	return nil
}

// Render draws the rail for a mode Content returned other than None.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, mode Mode, items []Item, props Props) ui.Element {
	cat := store.Copy()
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	title := cat.Text(copy.BoardMentioned)
	switch mode {
	case Running:
		title = cat.Text(copy.BoardRunning)
	case None:
		title = cat.Text(copy.ViewAtAGlance)
	}
	if props.Cards == nil {
		props.Cards = &Cards{}
	}
	cards := store.Views(domain.SlotHomeBoard)
	return ui.Column(c).Width(theme.FeedWidth).FillHeight().Transition(kit.Enter).Children(func() {
		ui.Row(c).Height(top + 8).PaddingStart(theme.Gutter).PaddingEnd(14).AlignItems(ui.End).DragWindow().Children(func() {
			ui.Row(c).Grow(1).Height(28).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
			})
			kit.Ghost(c, t, icons.ArrowUpRight, cat.Text(copy.BoardOpenGoals)).OnClick(func() { props.Navigate("/goals") })
		})
		ui.Scroll(c).Grow(1).PaddingX(16).PaddingY(14).Gap(10).Children(func() {
			actions(c, t, store, props)
			decisions := store.Decisions()
			now := time.Now()
			for _, it := range items {
				if it.Post.ID != "" {
					postCard(c.Key("post:"+it.Post.ID), t, store, cat, it.Post, props)
					continue
				}
				goalCard(c.Key(it.Goal.Key), t, cat, it.Goal, decisions, mode, now, props)
			}
			history(c, t, store, props)
			if len(cards) > 0 && len(items) > 0 {
				kit.SectionTitle(c, t, cat.Text(copy.ViewAtAGlance)).PaddingX(4).Margin(8, 0, 0, 0)
			}
			for _, v := range cards {
				pluginCard(c.Key("card:"+string(v.Plugin)+"/"+v.ID), t, store, cat, v, props)
			}
		})
	})
}

// goalCard is a goal as the board shows it: where it stands, what matters
// now, and, while it runs, each branch at work with its estimate. A
// question waiting on the user is named and opens the Feed's queue, where
// it is answered.
func goalCard(c *ui.Context, t theme.Tokens, cat copy.Catalog, g runtime.GoalSummary, decisions []runtime.Decision, mode Mode, now time.Time, props Props) {
	box := kit.Card(c, t).Padding(14).Gap(6).Transition(kit.Enter).Cursor(ui.CursorPointer).OnClick(func() { props.Navigate(goal.Path(g)) })
	if box.Hovered() {
		box.Background(t.Card.Mix(t.Text, 0.015))
	}
	pace := goal.PaceOf(g, now)
	box.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Height(22).Children(func() {
			key, _ := goal.Status(t, g.Status)
			goal.Mark(c, t, g)
			ui.Text(c, cat.Text(key)).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
			if g.Project.Name != "" {
				ui.Text(c, "·").FontSize(theme.Caption).TextColor(t.Faint)
				ui.Text(c, g.Project.Name).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…").Shrink(1)
			}
			ui.Box(c).Grow(1)
			if left := goal.LeftText(cat, pace.Left); left != "" {
				ui.Text(c, left).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum").SingleLine()
			}
		})
		ui.Text(c, g.Title).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text).LineHeight(1.35).MaxLines(2).Ellipsis("…")
		if mode == Running {
			for _, task := range g.Tasks {
				if task.Status != domain.GoalTaskRunning {
					continue
				}
				line := task.Title
				if task.Activity != "" {
					line += " · " + task.Activity
				}
				ui.Row(c.Key(string(task.ID))).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(10, 10)
					ui.Text(c, line).FontSize(theme.Body).TextColor(t.Muted).SingleLine().Ellipsis("…").Grow(1)
					if left := goal.LeftText(cat, pace.Branches[task.ID]); left != "" {
						ui.Text(c, left).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum").SingleLine()
					}
				})
			}
		} else if now := goal.Now(cat, g); now != "" {
			ui.Text(c, now).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45).MaxLines(2).Ellipsis("…")
		}
		if p := goal.Progress(cat, g); p != "" {
			ui.Text(c, p).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		}
		for _, d := range decisions {
			if d.GoalID != g.ID {
				continue
			}
			ask := ui.ButtonBase(c.Key("ask:" + d.Ask.ID)).PaddingX(10).PaddingY(7).Gap(7).Radius(theme.RadiusControl - 2).
				AlignItems(ui.Center).Background(t.FlatFace).Cursor(ui.CursorPointer).Label(cat.Text(copy.BoardDecide)).
				OnClick(func() { props.Navigate(goal.Path(g)) })
			ask.Children(func() {
				kit.Dot(c, t.Warning, 6)
				ui.Text(c, firstLine(d.Comment.Text)).FontSize(theme.Body).TextColor(t.Text).SingleLine().Ellipsis("…").Grow(1)
				ui.Icon(c, icons.ArrowUpRight).Size(12, 12).TextColor(t.Faint)
			})
			break
		}
	})
}

func postCard(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, p runtime.SurfaceSummary, props Props) {
	box := kit.Card(c, t).Padding(14).Gap(6).Transition(kit.Enter).Cursor(ui.CursorPointer).
		OnClick(func() { props.Navigate("/feed/" + p.ID) })
	if box.Hovered() {
		box.Background(t.Card.Mix(t.Text, 0.015))
	}
	key, icon := post.Kind(p.PostKind)
	box.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Height(22).Children(func() {
			ui.Icon(c, icon).Size(14, 14).TextColor(t.Muted)
			ui.Text(c, cat.Text(key)).FontSize(theme.Caption).TextColor(t.Muted).Grow(1)
			ui.Text(c, kit.Since(cat, p.UpdatedAt)).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		})
		ui.Text(c, p.Headline).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text).LineHeight(1.35).MaxLines(2).Ellipsis("…")
		if d, ok := store.Detail(runtime.SurfaceTarget{Kind: surface.Post, ID: p.ID}); ok {
			if why := d.Why(); why != "" {
				ui.Text(c, why).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45).MaxLines(2).Ellipsis("…")
			}
		}
	})
}

// pluginCard is a view a running plugin puts on Home, drawn with Orb's own
// components under the plugin's icon and title; the title leads to the
// plugin.
func pluginCard(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, v domain.PluginView, props Props) {
	box := kit.Card(c, t).Padding(14).Gap(10).Transition(kit.Enter)
	box.Children(func() {
		head := ui.ButtonBase(c).Label(v.Title).Cursor(ui.CursorPointer).Row().Gap(7).AlignItems(ui.Center).Height(22).
			OnClick(func() { props.Navigate(runtime.PluginPath(v.Plugin)) })
		head.Children(func() {
			ui.Icon(c, plugin.Icon(v.Icon, icons.Puzzle)).Size(14, 14).TextColor(t.Muted)
			ui.Text(c, v.Title).FontSize(theme.Caption).TextColor(pick(head.Hovered(), t.Text, t.Muted)).Grow(1)
		})
		switch {
		case v.Problem != "":
			ui.Text(c, v.Problem).FontSize(theme.Body).TextColor(t.Muted)
		case v.Tree != nil:
			plugin.View(c, t, cat, *v.Tree, plugin.ViewProps{
				State: props.Cards.state(string(v.Plugin) + "/" + v.ID),
				Open:  props.Navigate,
				Run:   func(a domain.ViewAction) { store.RunView(v.Plugin, v.ID, a) },
			})
		}
	})
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

func button(c *ui.Context, t theme.Tokens, title string, fn func()) {
	ui.ButtonBase(c).FillWidth().Label(title).Radius(8).Padding(9).Background(t.FlatFace).Cursor(ui.CursorPointer).OnClick(fn).Children(func() {
		ui.Text(c, title).FontSize(theme.Body).TextColor(t.Text).Grow(1).MaxLines(3).Ellipsis("…")
	})
}
func actions(c *ui.Context, t theme.Tokens, s *runtime.Store, props Props) {
	cat := s.Copy()
	if s.ActionsStatus.Stale {
		button(c, t, cat.Text("work.retry"), s.RefreshActions)
	}
	if s.HomeBadge() == 0 {
		return
	}
	kit.SectionTitle(c, t, cat.Text("work.actions"))
	for _, d := range s.Actions.Pending {
		path := "/goals/" + d.ID
		if d.Kind == surface.Post {
			path = "/feed/" + d.ID
		}
		button(c.Key(d.ID), t, d.Headline, func() { props.Navigate(path) })
	}
	for _, it := range s.ActionItems() {
		kit.Card(c.Key(string(it.ID)), t).Padding(12).Gap(8).Children(func() {
			ui.Text(c, it.Title).FontWeight(600).FontSize(theme.Body).TextColor(t.Text)
			if it.Body != "" {
				ui.Text(c, it.Body).FontSize(theme.Body).TextColor(t.Muted)
			}
			for _, a := range it.Actions {
				button(c.Key(a.ID), t, a.Label, func() {
					go func() {
						if err := s.Orb.Act(it.ID, a.ID); err != nil {
							s.Notice(runtime.Notice{Text: cat.Text("work.failed"), Type: "error"})
						}
						s.Dispatch(s.RefreshActions)
					}()
				})
			}
		})
	}
}
func history(c *ui.Context, t theme.Tokens, s *runtime.Store, props Props) {
	state := props.Cards
	cat := s.Copy()
	if len(s.Actions.Results) > 0 {
		button(c, t, cat.Text("work.history"), func() { state.history = !state.history })
		if state.history {
			for _, r := range s.Actions.Results {
				title := r.Title
				if title == "" {
					title = firstLine(r.Body)
				}
				button(c.Key(r.ID), t, title, func() {
					if state.selected == r.ID {
						state.selected = ""
					} else {
						state.selected = r.ID
						state.markdown = r.Body
						s.ExpandResult("", r, func(text string) {
							if state.selected == r.ID {
								state.markdown = text
							}
						})
					}
				})
				if state.selected == r.ID {
					ui.Text(c, state.markdown).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.5)
				}
			}
		}
	}
	if len(s.Actions.Legacy) > 0 {
		button(c, t, cat.Text("work.legacy"), func() { state.legacy = !state.legacy })
		if state.legacy {
			ui.TextInput(c, &state.search).FillWidth().Height(32).Placeholder(cat.Text("work.legacy")).TextColor(t.Text)
			for _, d := range s.Actions.Legacy {
				if strings.Contains(strings.ToLower(d.Headline), strings.ToLower(state.search)) {
					button(c.Key(d.ID), t, d.Headline, func() { props.Navigate("/feed/" + d.ID) })
				}
			}
		}
	}
}
