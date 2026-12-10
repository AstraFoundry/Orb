// Package feed is Home's column of messages Orb pushes: its posts, blocking
// first, and the feed items no post covers yet. A card only tells — a
// headline, why it matters, where it came up — and opens the Feed, where
// every decision is answered; Home itself asks nothing of the user.
package feed

import (
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/entities/post"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Props wire the feed to navigation.
type Props struct {
	Navigate func(path string)
}

// Render draws the feed column.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, props Props) ui.Element {
	cat := store.Copy()
	cards := store.PushedCards()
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
	icon                  *ui.SVG
	comments              int
	open                  func()
	dismiss               func()
}

func cardView(store *runtime.Store, cat copy.Catalog, fc runtime.FeedCard, props Props) view {
	if fc.IsPost() {
		p := fc.Post
		v := view{headline: p.Headline, open: func() { props.Navigate("/feed/" + p.ID) }}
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
		dismiss: func() { store.Orb.Dismiss(it.ID) }, open: func() { props.Navigate("/feed") }}
	if it.SessionID != "" {
		// Work Orb handed off: name the goal it serves, never the agent.
		v.source = cat.Text(copy.AppName)
		if g, _, ok := store.GoalOfSession(it.SessionID); ok {
			v.source, v.icon = g.Title, icons.Target
			v.open = func() { props.Navigate(goal.Path(g)) }
		}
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
			ui.Icon(c, v.icon).Size(14, 14).TextColor(t.Muted)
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
		if v.comments > 0 {
			label := cat.Format(copy.FeedCommentsN, v.comments)
			ui.Row(c).Height(20).Gap(4).AlignItems(ui.Center).Label(label).Children(func() {
				ui.Icon(c, icons.MessageCircle).Size(12, 12).TextColor(t.Faint)
				ui.Text(c, itoa(v.comments)).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
			})
		}
	})
}
