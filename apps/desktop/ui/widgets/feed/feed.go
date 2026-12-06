// Package feed is the column of things that came up while the user was
// elsewhere: a question an agent waits on, work that finished, something Orb
// watches that changed, a suggestion. Each card says what happened and
// offers what to do about it; resolved cards leave.
package feed

import (
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// Props wire the feed to navigation.
type Props struct {
	OpenSession func(id domain.SessionID)
}

// Render draws the feed column.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, props Props) ui.Element {
	cat := store.Copy()
	items := store.State.Feed
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	return ui.Column(c).Width(theme.FeedWidth).FillHeight().Children(func() {
		ui.Row(c).Height(top + 8).PaddingX(theme.Gutter).AlignItems(ui.End).DragWindow().Children(func() {
			ui.Text(c, cat.Text(copy.FeedTitle)).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
			if len(items) > 0 {
				ui.Text(c, itoa(len(items))).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum").MarginStart(8).MarginY(2)
			}
		})
		ui.Scroll(c).Grow(1).PaddingX(16).PaddingY(14).Gap(10).Children(func() {
			if len(items) == 0 {
				ui.Column(c.Key("empty")).Transition(kit.Enter).Children(func() {
					kit.EmptyNote(c, t, cat.Text(copy.FeedEmpty), cat.Text(copy.FeedEmptyDetail)).PaddingX(8)
				})
			}
			for _, it := range items {
				card(c.Key(it.ID), t, store, cat, it, props)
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

func card(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, it domain.FeedItem, props Props) {
	box := kit.Card(c, t).Padding(14).Gap(8).Transition(kit.Enter)
	if it.SessionID != "" {
		box.Cursor(ui.CursorPointer).OnClick(func() { props.OpenSession(it.SessionID) })
	}
	if box.Hovered() && it.SessionID != "" {
		box.Background(t.Card.Mix(t.Text, 0.015))
	}
	box.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			iconColor := t.Muted
			if it.Kind == domain.FeedNeedsYou {
				iconColor = t.Warning
			}
			if ag, ok := agentOf(store, it.SessionID); ok {
				agent.Mark(ag).Element(c, 15, t.Text)
				if it.Kind == domain.FeedNeedsYou {
					kit.Dot(c, t.Warning, 6)
				}
			} else {
				ui.Icon(c, kindIcon(it.Kind)).Size(14, 14).TextColor(iconColor)
			}
			ui.Text(c, it.Source).FontSize(theme.Caption).TextColor(t.Muted).SingleLine().Ellipsis("…").Grow(1)
			if box.Hovered() {
				kit.Ghost(c, t, icons.X, cat.Text(copy.FeedDismiss)).Size(22, 22).OnClick(func() { store.Orb.Dismiss(it.ID) })
			} else {
				ui.Text(c, kit.Since(cat, it.CreatedAt)).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum").Height(22)
			}
		})
		ui.Text(c, it.Title).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text).LineHeight(1.35).MaxLines(2).Ellipsis("…")
		if it.Body != "" {
			kit.Markdown(c, t, it.Body, theme.Body, true, false)
		}
		if len(it.Actions) > 0 {
			ui.Row(c).Gap(6).Margin(4, 0, 0, 0).Children(func() {
				for _, a := range it.Actions {
					a := a
					action(c.Key(a.ID), t, a, it.Kind == domain.FeedNeedsYou).OnClick(func() { _ = store.Orb.Act(it.ID, a.ID) })
				}
			})
		}
	})
}

// action is a card button: ink-filled for the lead action of a card that
// waits on the user (yellow is kept for Orb itself on this screen), a flat
// face otherwise.
func action(c *ui.Context, t theme.Tokens, a domain.FeedAction, urgent bool) ui.Element {
	e := ui.ButtonBase(c).Height(30).PaddingX(14).Radius(15).Center().Cursor(ui.CursorPointer)
	if a.Primary && urgent {
		bg := t.Text
		if e.Hovered() {
			bg = t.Text.Mix(t.Canvas, 0.14)
		}
		e.Background(bg).TextColor(t.Canvas)
	} else {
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
		ui.Text(c, a.Label).FontSize(theme.Body).FontWeight(500).SingleLine()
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
