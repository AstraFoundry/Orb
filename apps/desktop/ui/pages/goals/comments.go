package goals

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/core/surface"
	"orb.local/desktop/ui/entities/goal"
	"orb.local/desktop/ui/entities/post"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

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
		if r.target.Kind == surface.Goal {
			r.postLinks()
		}
		if len(threads) == 0 && len(r.followUps) == 0 {
			ui.Text(c, cat.Text(copy.FeedNoComments)).FontSize(theme.Body).TextColor(t.Faint)
			return
		}
		// Threads and follow-ups interleave by when they were written.
		next := 0
		for _, th := range threads {
			for next < len(r.followUps) && len(th.Comments) > 0 && r.followUps[next].At.Before(th.Comments[0].CreatedAt) {
				r.followUp(c.Key("followup:"+itoa(next)), r.followUps[next])
				next++
			}
			r.thread(c.Key(th.ID), th)
		}
		for ; next < len(r.followUps); next++ {
			r.followUp(c.Key("followup:"+itoa(next)), r.followUps[next])
		}
	})
}

// followUp is something the user added to the goal outside its comments,
// shown as their comment with where they said it. It has no thread to
// answer; the user answers Orb in the goal's own comments.
func (r *doc) followUp(c *ui.Context, q domain.GoalRequest) {
	t, cat := r.t, r.cat
	where := copy.GoalFollowUpTalk
	if kind, _ := goal.FollowUpSource(q); kind != "" {
		where = copy.GoalFollowUpComment
	}
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Transition(kit.Enter).Children(func() {
		avatar(c, t, cat, domain.FeedComment{Role: domain.CommentHuman}, 28)
		ui.Column(c).Grow(1).Gap(5).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Height(18).Children(func() {
				ui.Text(c, cat.Text(copy.RoleHuman)).FontSize(theme.Body).FontWeight(600).TextColor(t.Text).SingleLine()
				ui.Text(c, cat.Text(where)).FontSize(theme.Caption - 1).FontWeight(500).TextColor(t.Muted).
					PaddingX(6).Height(16).Radius(8).Background(t.FlatHover).SingleLine()
				if !q.At.IsZero() {
					ui.Text(c, kit.Since(cat, q.At)).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).
						Tooltip(q.At.Local().Format(time.DateTime))
				}
			})
			ui.Text(c, q.Text).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.5)
		})
	})
}

// postLinks open, in the Feed, the posts Orb wrote about the goal.
func (r *doc) postLinks() {
	c, t, cat := r.c, r.t, r.cat
	var linked []runtime.SurfaceSummary
	for _, p := range r.store.PrioritizedPosts() {
		if string(p.GoalID) == r.target.ID {
			linked = append(linked, p)
		}
	}
	if len(linked) == 0 || r.props.Navigate == nil {
		return
	}
	ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		for _, p := range linked {
			id := p.ID
			kit.Chip(c.Key(id), t, icons.ArrowUpRight, p.Headline, func() { r.props.Navigate("/feed/" + id) }).
				Tooltip(cat.Text(copy.FeedOpenPost))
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
// it annotates, what it says and the evidence it points to. Reply shows
// while the pointer is on it and answers its thread; a thread with an
// unsent draft says so at its root, where clicking takes the draft up.
func (r *doc) comment(c *ui.Context, cm surface.Comment, th surface.CommentThread, root bool) {
	t, cat, st := r.t, r.cat, r.st
	size := pick(root, float32(28), 22)
	box := ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start)
	hovered := box.Hovered()
	replying := root && st.ReplyTo == th.ID
	drafted := root && !replying && st.drafted(r.target, th.ID)
	box.Children(func() {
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
				ui.Box(c).Grow(1)
				switch {
				case drafted:
					link(c, t, cat.Text(copy.FeedDraft), true, func() { st.ReplyTo = th.ID })
				case hovered || replying:
					link(c, t, cat.Text(copy.FeedReply), replying, func() { st.ReplyTo = pick(replying, "", th.ID) })
				}
			})
			if root && th.Quote != "" {
				ui.Row(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
					ui.Box(c).Width(2).Radius(1).Background(t.Border)
					ui.Text(c, th.Quote).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Muted).MaxLines(2).Ellipsis("…")
				})
			}
			ui.Column(c).FillWidth().Children(func() {
				kit.Markdown(c, t, cm.Text, theme.Body, false, false)
			})
			if cm.Ask != nil {
				askState(c, t, cat, cm.Ask)
			}
			if len(cm.EvidenceRefs) > 0 {
				ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					for i, ref := range cm.EvidenceRefs {
						evidencePill(c.Key(i), t, r.store, cat, ref, r.target, r.props.Navigate)
					}
				})
			}
		})
	})
}

// link is a comment's quiet text button; on, it is in ink.
func link(c *ui.Context, t theme.Tokens, label string, on bool, onClick func()) {
	e := ui.ButtonBase(c).Height(20).PaddingX(6).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(label).OnClick(onClick)
	if e.Hovered() {
		e.Background(t.FlatFace)
	}
	e.Children(func() {
		ui.Text(c, label).FontSize(theme.Caption).FontWeight(500).TextColor(pick(on || e.Hovered(), t.Text, t.Faint)).SingleLine()
	})
}

// author names who wrote a comment: the user, or Orb. Work Orb handed to an
// agent speaks as Orb, under the name of the branch it came from.
func author(store *runtime.Store, cat copy.Catalog, cm domain.FeedComment) string {
	if cm.Role == domain.CommentHuman {
		return cat.Text(copy.RoleHuman)
	}
	name := cat.Text(copy.AppName)
	for _, ref := range cm.EvidenceRefs {
		if _, task, ok := store.GoalOfSession(ref.SessionID); ok && task.Title != "" {
			return name + " · " + task.Title
		}
	}
	return name
}

// avatar is Orb's own paper mark, or an ink disc for the user.
func avatar(c *ui.Context, t theme.Tokens, cat copy.Catalog, cm domain.FeedComment, size float32) {
	switch {
	case cm.Role == domain.CommentHuman:
		initial := []rune(cat.Text(copy.RoleHuman))[0:1]
		ui.Box(c).Size(size, size).Radius(size / 2).Center().Background(t.Text).Children(func() {
			ui.Text(c, string(initial)).FontSize(size * 0.42).FontWeight(600).TextColor(t.Canvas)
		})
	default:
		ui.Box(c).Size(size, size).Radius(size/2).Background(t.OrbPaper).Border(1, t.Border)
	}
}

// composer is the comment field under the stage: a reply to Orb, on a
// thread or new, and the explicit review request.
func (r *doc) composer() {
	c, t, cat, st := r.c, r.t, r.cat, r.st
	// One box, the field: no band or rule around it.
	ui.Column(c).FillWidth().Background(t.Canvas).Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(10, 36, 14, 36).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(readWidth).Gap(8).Children(func() {
				r.decision()
				if st.CardID != "" && st.ReplyTo == "" {
					filterChip(c, t, st.CardTitle, true, func() { st.CardID = "" })
				}
				if st.ReplyTo != "" {
					r.replyingTo()
				}
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					field := ui.Row(c).Grow(1).Height(40).Radius(20).PaddingStart(16).PaddingEnd(4).Gap(4).AlignItems(ui.Center).Background(t.FlatFace)
					field.Children(func() {
						ui.TextInput(c, &st.Draft).Placeholder(cat.Text(copy.FeedCommentHint)).Grow(1).Height(32).
							Background(ui.Transparent).Border(0, ui.Transparent).FontSize(theme.Body + 0.5).PlaceholderColor(t.Faint).TextColor(t.Text).
							FocusRing(false).OnSubmit(r.send)
						// One send key in the field; it rests until there is
						// something to send. A review is asked for in words.
						written := strings.TrimSpace(st.Draft) != ""
						b := ui.ButtonBase(c).Size(32, 32).Radius(16).Center().Label(cat.Text(copy.ComposerSend)).
							Background(pick(written, t.Text, t.FlatHover)).TextColor(pick(written, t.Canvas, t.Faint))
						if written {
							b.Cursor(ui.CursorPointer).OnClick(r.send)
						}
						b.Children(func() { ui.Icon(c, icons.ArrowUp).Size(16, 16) })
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

func (r *doc) send() {
	text := strings.TrimSpace(r.st.Draft)
	if text == "" {
		return
	}
	kind, id, parent := r.target.Kind, r.target.ID, r.st.ReplyTo
	if r.d.Board != nil && parent == "" && r.st.CardID != "" {
		d := runtime.Discussion{Text: text, CardID: r.st.CardID, AnchorRevision: r.d.Board.Revision}
		do(r.store, r.st, func(p runtime.SurfaceProvider) error {
			if err := r.store.Discuss(r.d.SurfaceTarget, d); err != nil {
				return err
			}
			r.store.Apply(func() {
				if r.st.Draft == text {
					r.st.Draft = ""
					r.st.CardID = ""
				}
			})
			return nil
		})
		return
	}
	r.st.Draft, r.st.ReplyTo = "", ""
	do(r.store, r.st, func(p runtime.SurfaceProvider) error { return p.PostComment(kind, id, text, parent, "", "") })
}

// askState is where a comment's decision stands: waiting (answered in the
// strip above the composer, the one place to act), the answer, or gone.
func askState(c *ui.Context, t theme.Tokens, cat copy.Catalog, ask *domain.CommentAsk) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		switch {
		case ask.Answered != "":
			label := ask.Answered
			for _, o := range ask.Options {
				if o.Value == ask.Answered {
					label = o.Label
				}
			}
			ui.Icon(c, icons.Check).Size(12, 12).TextColor(t.Text)
			ui.Text(c, label).FontSize(theme.Caption).TextColor(t.Text)
		case ask.Expired:
			ui.Text(c, cat.Text(copy.FeedAskExpired)).FontSize(theme.Caption).TextColor(t.Muted)
		default:
			kit.Dot(c, t.Warning, 6)
			ui.Text(c, cat.Text(copy.FeedAskWaiting)).FontSize(theme.Caption).TextColor(t.Muted)
		}
	})
}

// decision pins the oldest pending decision in the comments above the
// composer: who asks, what, the literal command, and the answers.
func (r *doc) decision() {
	c, t, cat := r.c, r.t, r.cat
	for _, th := range r.d.Comments.Threads {
		for _, cm := range th.Comments {
			ask := cm.Ask
			if ask == nil || ask.Answered != "" || ask.Expired {
				continue
			}
			kit.Card(c.Key("decision"), t).Padding(12, 14).Gap(8).Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					kit.Dot(c, t.Warning, 6)
					ui.Text(c, author(r.store, cat, cm.FeedComment)).FontSize(theme.Caption).FontWeight(600).TextColor(t.Text)
				})
				ui.Text(c, cm.Text).FontSize(theme.Body).TextColor(t.Text).LineHeight(1.5).MaxLines(3).Ellipsis("…")
				if ask.Detail != "" {
					ui.Text(c, ask.Detail).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Text).Padding(6, 9).Radius(8).Background(t.FlatFace).MaxLines(3).Ellipsis("…")
				}
				ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
					for _, o := range ask.Options {
						value, id, kind, target := o.Value, ask.ID, r.target.Kind, r.target.ID
						b := ui.ButtonBase(c.Key(o.Value)).Height(30).PaddingX(13).Radius(15).Center().Cursor(ui.CursorPointer).Background(t.FlatFace)
						if b.Hovered() {
							b.Background(t.FlatHover)
						}
						b.OnClick(func() {
							store, st := r.store, r.st
							label := cat.Text(copy.FeedAnswered) + " · " + o.Label
							if o.Kind == "reject" {
								label = cat.Text(copy.RequestDenied)
							}
							do(store, st, func(p runtime.SurfaceProvider) error {
								if err := p.PostAnswer(kind, target, id, value); err != nil {
									return err
								}
								store.Apply(func() { st.answered = label })
								return nil
							})
						})
						b.Children(func() { ui.Text(c, o.Label).FontSize(theme.Body).FontWeight(500).TextColor(t.Text) })
					}
					ui.Box(c).Grow(1)
					thread := th.ID
					link(c, t, cat.Text(copy.FeedReply), false, func() { r.st.ReplyTo = thread })
				})
			})
			return
		}
	}
}
