package feed

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/agent"
	"orb.local/desktop/ui/entities/post"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// mentionable are the agents the composer offers after "@".
var mentionable = []domain.AgentID{"claude", "codex", "cursor", "gemini"}

// comments are the post's threads: a comment with its replies under it, one
// level deep.
func (r *doc) comments() {
	c, t, cat := r.c, r.t, r.cat
	threads := r.d.Comments.Threads
	ui.Column(c).FillWidth().Gap(14).Margin(18, 0, 0, 0).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.FeedComments))
			if n := r.d.CommentCount(); n > 0 {
				ui.Text(c, itoa(n)).Font(theme.MonoFont).FontSize(theme.Caption - 0.5).TextColor(t.Faint)
			}
			ui.Box(c).Grow(1).Height(1).Background(t.Hairline)
		})
		if len(threads) == 0 {
			ui.Text(c, cat.Text(copy.FeedNoComments)).FontSize(theme.Body).TextColor(t.Faint)
			return
		}
		for _, th := range threads {
			r.thread(c.Key(th.ID), th)
		}
	})
}

func (r *doc) thread(c *ui.Context, th surface.CommentThread) {
	if len(th.Comments) == 0 {
		return
	}
	t := r.t
	ui.Column(c).FillWidth().Gap(10).Transition(kit.Enter).Children(func() {
		r.comment(c.Key(th.Comments[0].ID), th.Comments[0], th, true)
		if len(th.Comments) == 1 {
			return
		}
		ui.Column(c).FillWidth().Gap(10).Margin(0, 0, 0, 38).Padding(10, 12).Radius(theme.RadiusCard - 4).Background(t.FlatFace).Children(func() {
			for _, cm := range th.Comments[1:] {
				r.comment(c.Key(cm.ID), cm, th, false)
			}
		})
	})
}

// comment is one comment: who wrote it and in what role, when, the passage
// it annotates, what it says and the evidence it points to.
func (r *doc) comment(c *ui.Context, cm surface.Comment, th surface.CommentThread, root bool) {
	t, cat := r.t, r.cat
	size := pick(root, float32(28), 22)
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
		avatar(c, t, cat, cm.FeedComment, size)
		ui.Column(c).Grow(1).Gap(5).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Height(pick(root, float32(18), 16)).Children(func() {
				ui.Text(c, author(r.store, cat, cm.FeedComment)).FontSize(theme.Body).FontWeight(600).TextColor(t.Text).SingleLine()
				if cm.Role != domain.CommentHuman {
					ui.Text(c, cat.Text(post.Role(cm.Role))).FontSize(theme.Caption - 1).FontWeight(500).TextColor(t.Muted).
						PaddingX(6).Height(16).Radius(8).Background(t.FlatHover).SingleLine()
				}
				ui.Text(c, kit.Since(cat, cm.CreatedAt)).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).
					Tooltip(cm.CreatedAt.Local().Format(time.DateTime))
			})
			if root && th.Quote != "" {
				ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
					ui.Box(c).Width(2).Radius(1).Background(t.Border)
					ui.Text(c, th.Quote).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Muted).MaxLines(2).Ellipsis("…")
				})
			}
			ui.Text(c, cm.Text).FontSize(theme.Body).LineHeight(1.55).TextColor(t.Text)
			if len(cm.EvidenceRefs) > 0 || root {
				ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					for i, ref := range cm.EvidenceRefs {
						evidencePill(c.Key(i), t, r.store, cat, ref, r.props.OpenSession)
					}
					if root {
						e := ui.ButtonBase(c).Height(24).PaddingX(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).
							OnClick(func() { r.st.ReplyTo = th.ID })
						e.Children(func() {
							ui.Text(c, cat.Text(copy.FeedReply)).FontSize(theme.Caption).FontWeight(500).TextColor(pick(e.Hovered(), t.Text, t.Faint))
						})
					}
				})
			}
		})
	})
}

func author(store *runtime.Store, cat copy.Catalog, cm domain.FeedComment) string {
	switch {
	case cm.AgentID != "":
		return agent.Name(store.State.Agents, cm.AgentID)
	case cm.Role == domain.CommentHuman:
		return cat.Text(copy.RoleHuman)
	}
	return cat.Text(copy.AppName)
}

// avatar is the agent's tile, Orb's own paper mark for what Orb watched, or
// an ink disc for the user.
func avatar(c *ui.Context, t theme.Tokens, cat copy.Catalog, cm domain.FeedComment, size float32) {
	switch {
	case cm.AgentID != "":
		agent.Tile(c, t, cm.AgentID, size)
	case cm.Role == domain.CommentHuman:
		initial := []rune(cat.Text(copy.RoleHuman))[0:1]
		ui.Box(c).Size(size, size).Radius(size / 2).Center().Background(t.Text).Children(func() {
			ui.Text(c, string(initial)).FontSize(size * 0.42).FontWeight(600).TextColor(t.Canvas)
		})
	default:
		ui.Box(c).Size(size, size).Radius(size/2).Background(t.OrbPaper).Border(1, t.Border)
	}
}

// composer is the comment field under the stage: a reply to a thread or a
// new comment, "@" to bring an agent in, and the explicit review request.
func (r *doc) composer() {
	c, t, cat, st := r.c, r.t, r.cat, r.st
	ui.Column(c).FillWidth().Background(t.Canvas).Children(func() {
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(10, 36, 14, 36).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(readWidth).Gap(8).Children(func() {
				if st.ReplyTo != "" {
					r.replyingTo()
				}
				if prefix, ok := mentioning(st.Draft); ok {
					r.mentions(prefix)
				}
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					field := ui.Row(c).Grow(1).Height(40).Radius(20).PaddingStart(16).PaddingEnd(4).Gap(4).AlignItems(ui.Center).Background(t.FlatFace)
					field.Children(func() {
						ui.TextInput(c, &st.Draft).Placeholder(cat.Text(copy.FeedCommentHint)).Grow(1).Height(32).
							Background(ui.Transparent).Border(0, ui.Transparent).FontSize(theme.Body + 0.5).PlaceholderColor(t.Faint).TextColor(t.Text).
							FocusRing(false).OnSubmit(r.send)
						if strings.TrimSpace(st.Draft) != "" {
							b := ui.ButtonBase(c).Size(32, 32).Radius(16).Center().Cursor(ui.CursorPointer).Label(cat.Text(copy.ComposerSend)).
								Background(t.Text).TextColor(t.Canvas).OnClick(r.send)
							b.Transition(ui.ElementTransition{Animation: &theme.Appear, Enter: &ui.Motion{Scale: 0.6, Opacity: 0}, Exit: &ui.Motion{Scale: 0.6, Opacity: 0}})
							b.Children(func() { ui.Icon(c, icons.ArrowUp).Size(16, 16) })
						}
					})
					review := ui.ButtonBase(c).Height(40).PaddingX(14).Gap(7).Radius(20).AlignItems(ui.Center).Cursor(ui.CursorPointer).
						Border(1, t.Border).Tooltip(cat.Text(copy.FeedAskReviewD)).OnClick(r.askReview)
					if review.Hovered() {
						review.Background(t.FlatFace)
					}
					if review.Pressed() {
						review.Scale(0.98, 0.98)
					}
					review.Children(func() {
						ui.Icon(c, icons.UserCheck).Size(15, 15).TextColor(t.Text)
						ui.Text(c, cat.Text(copy.FeedAskReview)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine()
					})
				})
			})
		})
	})
}

func (r *doc) replyingTo() {
	c, t, cat, st := r.c, r.t, r.cat, r.st
	name := ""
	for _, th := range r.d.Comments.Threads {
		if th.ID == st.ReplyTo && len(th.Comments) > 0 {
			name = author(r.store, cat, th.Comments[0].FeedComment)
		}
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingStart(12).Children(func() {
		ui.Icon(c, icons.MessageCircle).Size(12, 12).TextColor(t.Faint)
		ui.Text(c, cat.Text(copy.FeedReply)+" · "+name).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
		kit.Ghost(c, t, icons.X, cat.Text(copy.Close)).Size(20, 20).OnClick(func() { st.ReplyTo = "" })
	})
}

// mentioning reports the word being typed after "@" at the end of draft.
func mentioning(draft string) (string, bool) {
	i := strings.LastIndexAny(draft, " \n")
	word := draft[i+1:]
	if !strings.HasPrefix(word, "@") {
		return "", false
	}
	return strings.ToLower(word[1:]), true
}

func (r *doc) mentions(prefix string) {
	c, t, st := r.c, r.t, r.st
	ui.Row(c.Key("mentions")).Gap(6).PaddingStart(8).Transition(kit.Enter).Children(func() {
		for _, id := range mentionable {
			if !strings.HasPrefix(string(id), prefix) {
				continue
			}
			id := id
			e := ui.ButtonBase(c.Key(id)).Height(28).PaddingX(10).Gap(6).Radius(14).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				Background(t.Card).Border(1, t.Border).Label("@" + string(id)).OnClick(func() {
				i := strings.LastIndex(st.Draft, "@")
				st.Draft = st.Draft[:i] + "@" + string(id) + " "
			})
			if e.Hovered() {
				e.Background(t.FlatFace)
			}
			e.Children(func() {
				agent.Mark(id).Element(c, 13, t.Text)
				ui.Text(c, "@"+string(id)).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Text)
			})
		}
	})
}

func (r *doc) send() {
	text := strings.TrimSpace(r.st.Draft)
	if text == "" {
		return
	}
	kind, id, parent := r.target.Kind, r.target.ID, r.st.ReplyTo
	r.st.Draft, r.st.ReplyTo = "", ""
	do(r.store, r.st, func(p runtime.SurfaceProvider) error { return p.PostComment(kind, id, text, parent, "", "") })
}
