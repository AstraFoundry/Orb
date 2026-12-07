// Package feed is Home's column of what came up while the user was
// elsewhere: posts from the agents and Orb, blocking first, and the feed
// items no post covers yet. Each card is a headline and why it matters,
// with the decisions it waits on; the feed page has the rest.
package feed

import (
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/post"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Props wire the feed to navigation.
type Props struct {
	OpenSession func(id domain.SessionID)
	Navigate    func(path string)
}

// Render draws the feed column.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, props Props) ui.Element {
	cat := store.Copy()
	cards := store.FeedCards()
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	return ui.Column(c).Width(theme.FeedWidth).FillHeight().Children(func() {
		ui.Row(c).Height(top + 8).PaddingStart(theme.Gutter).PaddingEnd(14).AlignItems(ui.End).DragWindow().Children(func() {
			ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Height(28).Children(func() {
				ui.Text(c, cat.Text(copy.FeedTitle)).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
				if len(cards) > 0 {
					ui.Text(c, itoa(len(cards))).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
				}
			})
			kit.Ghost(c, t, icons.ArrowUpRight, cat.Text(copy.FeedOpen)).OnClick(func() { props.Navigate("/feed") })
		})
		ui.Scroll(c).Grow(1).PaddingX(16).PaddingY(14).Gap(10).Children(func() {
			if len(cards) == 0 {
				ui.Column(c.Key("empty")).Transition(kit.Enter).Children(func() {
					kit.EmptyNote(c, t, cat.Text(copy.FeedEmpty), cat.Text(copy.FeedEmptyDetail)).PaddingX(8)
				})
			}
			for _, fc := range cards {
				key := "item:" + string(fc.Item.ID)
				if fc.IsPost() {
					key = "post:" + fc.Post.ID
				}
				card(c.Key(key), t, store, cat, fc, props)
			}
		})
	})
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func kindIcon(k domain.FeedKind) *ui.SVG {
	switch k {
	case domain.FeedNeedsYou:
		return icons.Hand
	case domain.FeedSessionDone:
		return icons.CircleCheck
	case domain.FeedBrief:
		return icons.Sparkles
	case domain.FeedWatch:
		return icons.Eye
	case domain.FeedSuggestion:
		return icons.Zap
	case domain.FeedLearned:
		return icons.Package
	}
	return icons.Bell
}

// view is what a card shows, from a post or a bare feed item.
type view struct {
	headline, why, source string
	agents                []domain.AgentID
	icon                  *ui.SVG
	comments              int
	open                  func()
	dismiss               func()
}

func cardView(store *runtime.Store, cat copy.Catalog, fc runtime.FeedCard, props Props) view {
	if fc.IsPost() {
		p := fc.Post
		v := view{headline: p.Headline, agents: store.PostAgents(p), open: func() { props.Navigate("/feed/" + p.ID) }}
		key, icon := post.Kind(p.PostKind)
		v.source, v.icon = cat.Text(key), icon
		if d, ok := store.Detail(p.SurfaceTarget); ok {
			v.why, v.comments = d.Why(), d.CommentCount()
			if takeaways := d.Takeaways(); v.why == "" && len(takeaways) > 0 {
				v.why = takeaways[0]
			}
		}
		return v
	}
	it := fc.Item
	v := view{headline: it.Title, why: kit.Plain(it.Body), source: it.Source, icon: kindIcon(it.Kind),
		dismiss: func() { store.Orb.Dismiss(it.ID) }}
	if ag, ok := agentOf(store, it.SessionID); ok {
		v.agents = []domain.AgentID{ag}
		v.open = func() { props.OpenSession(it.SessionID) }
	}
	return v
}

func card(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, fc runtime.FeedCard, props Props) {
	v := cardView(store, cat, fc, props)
	box := kit.Card(c, t).Padding(14).Gap(6).Transition(kit.Enter)
	if v.open != nil {
		box.Cursor(ui.CursorPointer).OnClick(v.open)
		if box.Hovered() {
			box.Background(t.Card.Mix(t.Text, 0.015))
		}
	}
	box.Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Height(22).Children(func() {
			_, rank := post.Rank(t, fc.Rank)
			if fc.Rank == domain.FeedBlocking {
				kit.Dot(c, rank, 6)
			}
			if len(v.agents) > 0 {
				agent.Mark(v.agents[0]).Element(c, 14, t.Text)
			} else {
				ui.Icon(c, v.icon).Size(14, 14).TextColor(t.Muted)
			}
			ui.Text(c, v.source).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…").Grow(1)
			if v.dismiss != nil && box.Hovered() {
				kit.Ghost(c, t, icons.X, cat.Text(copy.FeedDismiss)).Size(22, 22).OnClick(v.dismiss)
			} else {
				ui.Text(c, kit.Since(cat, fc.At)).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
			}
		})
		ui.Text(c, v.headline).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text).LineHeight(1.35).MaxLines(2).Ellipsis("…")
		if v.why != "" {
			ui.Text(c, v.why).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.45).SingleLine().Ellipsis("…")
		}
		if len(fc.Actions) == 0 && v.comments == 0 {
			return
		}
		ui.Row(c).Gap(6).Margin(6, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			for _, a := range fc.Actions {
				a := a
				action(c.Key(string(a.Item)+"/"+a.Action.ID), t, a).OnClick(func() { _ = store.Orb.Act(a.Item, a.Action.ID) })
			}
			ui.Box(c).Grow(1)
			if v.comments > 0 {
				label := cat.Format(copy.FeedCommentsN, v.comments)
				ui.Row(c).Height(22).PaddingX(8).Gap(4).Radius(11).AlignItems(ui.Center).Background(t.FlatFace).
					Label(label).Tooltip(label).Children(func() {
					ui.Icon(c, icons.MessageCircle).Size(12, 12).TextColor(t.Muted)
					ui.Text(c, itoa(v.comments)).FontSize(theme.Caption).TextColor(t.Muted).FontFeatures("tnum")
				})
			}
		})
	})
}

// action is a card button. A decision that waits on the user is in ink
// (yellow is kept for Orb itself on this screen): its lead action filled,
// the others outlined. Other actions have a flat face.
func action(c *ui.Context, t theme.Tokens, a runtime.FeedCardAction) ui.Element {
	e := ui.ButtonBase(c).Height(28).PaddingX(13).Radius(14).Center().Cursor(ui.CursorPointer)
	switch {
	case a.Urgent && a.Action.Primary:
		bg := t.Text
		if e.Hovered() {
			bg = t.Text.Mix(t.Canvas, 0.14)
		}
		e.Background(bg).TextColor(t.Canvas)
	case a.Urgent:
		e.Border(1, t.Text.Alpha(0.7)).TextColor(t.Text)
		if e.Hovered() {
			e.Background(t.FlatFace)
		}
	default:
		bg := t.FlatFace
		if e.Hovered() {
			bg = t.FlatHover
		}
		e.Background(bg).TextColor(t.Text)
	}
	if e.Pressed() {
		e.Scale(0.97, 0.97)
	}
	return e.Children(func() {
		ui.Text(c, a.Action.Label).FontSize(theme.Body).FontWeight(500).SingleLine()
	})
}

func agentOf(store *runtime.Store, id domain.SessionID) (domain.AgentID, bool) {
	if id == "" {
		return "", false
	}
	for _, s := range store.State.Sessions {
		if s.ID == id {
			return s.AgentID, true
		}
	}
	return "", false
}
