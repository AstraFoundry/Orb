// Package goals draws work boards and their legacy deliverables.
package goals

import (
	"errors"
	"fmt"
	"strings"
	"time"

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

// Filters of the post list, in strip order.
const (
	FilterAll = iota
	FilterBlocking
	FilterDeliverables
	FilterWatch
	FilterIdeas
)

// Section is which stream a page shows.
type Section int

const (
	// Posts is the Feed: what Orb wrote for the user.
	Posts Section = iota
	// Goals are the outcomes Orb works toward.
	Goals
)

// State is a page's own state, kept by the app: one for each section.
type State struct {
	resultBodies                                   map[string]string
	CardID, CardTitle, PlanDraft, EditOp, EditCard string
	Base                                           int64
	// Filter narrows the Feed's posts.
	Filter   int
	Selected runtime.SurfaceTarget
	// Draft is what the composer holds for the post or goal shown and the
	// thread it answers; ReplyTo is that thread, empty for a new one.
	Draft   string
	ReplyTo string
	// drafts keeps unsent drafts by place (draftKey), so each stays where
	// it was written; draftAt is the place Draft belongs to, and replyBy
	// the thread each post or goal was answering.
	drafts  map[string]string
	replyBy map[string]string
	draftAt string
	focus   runtime.SurfaceTarget
	// failed is the toast a failed change leaves for the next frame.
	failed   copy.Key
	answered string
	open     map[string]bool
}

// Props wire the page to navigation and to the post or goal the route names.
type Props struct {
	Section  Section
	Navigate func(path string)
	Focus    runtime.SurfaceTarget
}

// Render draws the page.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, st *State, props Props) {
	cat := store.Copy()
	if props.Focus != st.focus {
		st.focus = props.Focus
		if props.Focus.ID != "" {
			st.Selected = props.Focus
			st.Filter = FilterAll
		}
	}
	if st.answered != "" {
		c.AddToast(ui.Toast{ID: "answer-receipt", Title: st.answered, Type: "success"})
		st.answered = ""
	}
	if st.failed != "" {
		c.AddToast(ui.Toast{ID: "feed-failed", Title: cat.Text(st.failed), Type: "error"})
		st.failed = ""
	}
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Height(top).FillWidth().PaddingStart(theme.Gutter).PaddingEnd(theme.DockReserve).AlignItems(ui.Center).Gap(8).DragWindow().Children(func() {
			title, n, waiting := copy.FeedTitle, store.FeedBadge(), copy.FeedBlockingN
			if props.Section == Goals {
				title, n, waiting = copy.NavGoals, store.GoalsBadge(), copy.GoalsWaitingN
			}
			ui.Text(c, cat.Text(title)).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
			if n > 0 {
				label := cat.Format(waiting, n)
				ui.Row(c).Gap(5).AlignItems(ui.Center).Label(label).Tooltip(label).Children(func() {
					kit.Dot(c, t.Warning, 6)
					ui.Text(c, itoa(n)).FontSize(theme.Caption).FontWeight(600).TextColor(t.Text).FontFeatures("tnum")
				})
			}
			ui.Box(c).Grow(1)
			kit.Ghost(c, t, icons.RefreshCw, cat.Text(copy.FeedRefresh)).OnClick(store.RefreshSurfaces)
		})
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
		if store.SurfaceView != nil {
			ui.WebView(c, store.SurfaceView).Grow(1).FillWidth()
			return
		}
		ui.Row(c).Grow(1).FillWidth().AlignItems(ui.Stretch).Children(func() {
			master(c, t, store, cat, st, props.Section)
			ui.Box(c).Width(1).FillHeight().Background(t.Border)
			stage(c, t, store, cat, st, props)
		})
	})
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}

// posts are the posts the filter keeps, by priority; muted ones last.
func posts(store *runtime.Store, filter int) []runtime.SurfaceSummary {
	var kept, muted []runtime.SurfaceSummary
	for _, p := range store.PrioritizedPosts() {
		switch filter {
		case FilterBlocking:
			if p.Rank != domain.FeedBlocking {
				continue
			}
		case FilterDeliverables:
			if p.PostKind != domain.PostDeliverable {
				continue
			}
		case FilterWatch:
			if p.PostKind != domain.PostWatch && p.PostKind != domain.PostBrief {
				continue
			}
		case FilterIdeas:
			if p.PostKind != domain.PostIdea {
				continue
			}
		}
		if d, ok := store.Detail(p.SurfaceTarget); ok && d.Delivery != nil && d.Delivery.Muted {
			muted = append(muted, p)
			continue
		}
		kept = append(kept, p)
	}
	return append(kept, muted...)
}

// master is the list column: the Feed's filters and posts, or the goals.
func master(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, section Section) {
	ui.Column(c).Width(theme.FeedWidth).FillHeight().Background(t.Sidebar).Children(func() {
		if section == Posts {
			ui.Row(c).Padding(12, 14, 8, 14).Gap(2).AlignItems(ui.Center).Children(func() {
				for i, k := range []copy.Key{copy.FeedAll, copy.FeedBlocking, copy.FeedDelivered, copy.FeedWatching, copy.FeedIdeas} {
					filterChip(c.Key(k), t, cat.Text(k), st.Filter == i, func() { st.Filter = i })
				}
			})
		}
		ui.Scroll(c).Grow(1).FillWidth().Dividers(1, t.Hairline).Children(func() {
			if section == Goals {
				goals := store.Goals()
				if len(goals) == 0 {
					kit.EmptyNote(c, t, cat.Text(copy.GoalNone), "")
				}
				groups := goal.ByProject(goals)
				for _, grp := range groups {
					if len(groups) > 1 || grp.Project.ID != "" {
						projectHead(c.Key("project:"+string(grp.Project.ID)), t, cat, grp)
					}
					for _, g := range grp.Goals {
						goalRow(c.Key(g.Key), t, cat, g, st)
					}
				}
				return
			}
			list := posts(store, st.Filter)
			if len(list) == 0 {
				kit.EmptyNote(c, t, cat.Text(copy.FeedNoneHere), "")
			}
			for _, p := range list {
				postRow(c.Key(p.ID), t, store, cat, p, st)
			}
		})
	})
}

// projectHead names a project's group of goals: its name and how its goals
// stand. It is a label: no fold, no face (ADR 023).
func projectHead(c *ui.Context, t theme.Tokens, cat copy.Catalog, grp goal.ProjectGroup) {
	name := grp.Project.Name
	if grp.Project.ID == "" {
		name = cat.Text(copy.GoalNoProject)
	}
	var parts []string
	if grp.Waiting > 0 {
		parts = append(parts, cat.Format(copy.GoalNeedYouN, grp.Waiting))
	}
	if grp.Running > 0 {
		parts = append(parts, cat.Format(copy.GoalInProgressN, grp.Running))
	}
	ui.Row(c).FillWidth().Padding(14, 14, 6, 14).Gap(7).AlignItems(ui.Center).Children(func() {
		if glyph, ok := icons.Named(grp.Project.Glyph); ok && grp.Project.Color != "" {
			// The superagent's own mark for a project no image marks.
			ui.Box(c).Size(16, 16).Radius(4).Center().Background(ui.Hex(grp.Project.Color)).Children(func() {
				ui.Icon(c, glyph).Size(11, 11).TextColor(glyphInk(t, grp.Project.Color))
			})
		} else {
			ui.Icon(c, icons.Folder).Size(13, 13).TextColor(t.Faint)
		}
		ui.Text(c, name).FontSize(theme.Caption).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
		ui.Box(c).Grow(1)
		if len(parts) > 0 {
			ui.Text(c, strings.Join(parts, " · ")).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).SingleLine()
		}
	})
}

// glyphInk is the card face on a dark project color and ink on a light
// one, so the glyph keeps its contrast whatever color the superagent chose.
// The project color is data the superagent picked, not a view color.
func glyphInk(t theme.Tokens, hex string) ui.Color {
	var r, g, b int
	if _, err := fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &r, &g, &b); err == nil &&
		0.299*float64(r)+0.587*float64(g)+0.114*float64(b) > 165 {
		return t.AccentText
	}
	return theme.For(false).Card
}

func filterChip(c *ui.Context, t theme.Tokens, label string, on bool, onClick func()) {
	e := ui.ButtonBase(c).Height(24).PaddingX(8).Radius(12).Center().Cursor(ui.CursorPointer).Label(label).OnClick(onClick)
	switch {
	case on:
		e.Background(t.FlatHover)
	case e.Hovered():
		e.Background(t.FlatFace)
	}
	e.Children(func() {
		ui.Text(c, label).FontSize(theme.Caption).FontWeight(pick(on, 600, 400)).TextColor(pick(on, t.Text, t.Muted)).SingleLine()
	})
}

// listRow is a row of the master list, which is flat chrome: no row has a
// face at rest, and a row that waits on the user shows it only by its status
// dot, so a face never reads as pinned. Hover darkens to the flat face; the
// selected row and a press sit a step darker, never lighter than the list.
// No row carries an edge bar or a status wash.
func listRow(c *ui.Context, t theme.Tokens, selected bool, onClick func(), body func(hovered bool)) {
	e := ui.ButtonBase(c).FillWidth().Padding(11, 14, 11, 14).AlignItems(ui.Stretch).Cursor(ui.CursorPointer).OnClick(onClick)
	switch {
	case selected, e.Pressed():
		e.Background(t.FlatHover)
	case e.Hovered():
		e.Background(t.FlatFace)
	}
	hovered := e.Hovered()
	e.Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() { body(hovered) })
	})
}

func postRow(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, p runtime.SurfaceSummary, st *State) {
	d, _ := store.Detail(p.SurfaceTarget)
	selected := st.Selected == p.SurfaceTarget
	muted := d.Delivery != nil && d.Delivery.Muted
	pinned := d.Delivery != nil && d.Delivery.Pinned
	ink := pick(muted, t.Faint, t.Text)
	listRow(c, t, selected, func() { st.Selected = p.SurfaceTarget }, func(hovered bool) {
		kind, icon := post.Kind(p.PostKind)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Height(16).Children(func() {
			ui.Icon(c, icon).Size(12, 12).TextColor(t.Muted)
			ui.Text(c, cat.Text(kind)).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
			if pinned {
				ui.Icon(c, icons.Pin).Size(11, 11).TextColor(t.Faint)
			}
			ui.Box(c).Grow(1)
			ui.Text(c, kit.Since(cat, p.UpdatedAt)).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).FontFeatures("tnum").
				Tooltip(p.UpdatedAt.Local().Format(time.DateTime))
		})
		ui.Text(c, p.Headline).FontSize(theme.Body + 0.5).FontWeight(pick(selected, 600, 500)).TextColor(ink).LineHeight(1.35).MaxLines(2).Ellipsis("…")
		if why := d.Why(); why != "" {
			ui.Text(c, why).FontSize(theme.Caption + 0.5).TextColor(pick(muted, t.Faint, t.Muted)).SingleLine().Ellipsis("…")
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Height(20).Children(func() {
			draftMark(c, t, cat, st, p.SurfaceTarget)
			if g, ok := store.Goal(p.GoalID); ok && p.GoalID != "" {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.Target).Size(11, 11).TextColor(t.Faint)
					ui.Text(c, g.Title).FontSize(theme.Caption - 0.5).TextColor(t.Faint).SingleLine().Ellipsis("…").MaxWidth(180)
				})
			}
			if n := d.CommentCount(); n > 0 {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Tooltip(cat.Format(copy.FeedCommentsN, n)).Children(func() {
					ui.Icon(c, icons.MessageCircle).Size(11, 11).TextColor(t.Faint)
					ui.Text(c, itoa(n)).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint)
				})
			}
			ui.Box(c).Grow(1)
			if hovered && store.Surfaces != nil {
				pinLabel := cat.Text(pick(pinned, copy.FeedUnpin, copy.FeedPin))
				muteLabel := cat.Text(pick(muted, copy.FeedUnmute, copy.FeedMute))
				kit.Ghost(c, t, pick(pinned, icons.PinOff, icons.Pin), pinLabel).Size(22, 22).
					OnClick(func() { setDelivery(store, st, p.ID, !pinned, muted) })
				kit.Ghost(c, t, pick(muted, icons.Bell, icons.BellOff), muteLabel).Size(22, 22).
					OnClick(func() { setDelivery(store, st, p.ID, pinned, !muted) })
			}
		})
	})
}

// draftMark says a list row has an unsent draft.
func draftMark(c *ui.Context, t theme.Tokens, cat copy.Catalog, st *State, target runtime.SurfaceTarget) {
	if st.hasDrafts(target) {
		ui.Text(c, cat.Text(copy.FeedDraft)).FontSize(theme.Caption - 0.5).FontWeight(500).TextColor(t.Muted).SingleLine()
	}
}

// goalRow is a goal in the list: its status, title, the branch that matters
// now, and how far it has come.
func goalRow(c *ui.Context, t theme.Tokens, cat copy.Catalog, g runtime.GoalSummary, st *State) {
	target := runtime.GoalTarget(g.ID)
	statusKey, _ := goal.Status(t, g.Status)
	selected := st.Selected == target
	listRow(c, t, selected, func() { st.Selected = target }, func(bool) {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Height(16).Children(func() {
			goal.Mark(c, t, g)
			ui.Text(c, cat.Text(statusKey)).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
			ui.Box(c).Grow(1)
			ui.Text(c, kit.Since(cat, g.UpdatedAt)).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).FontFeatures("tnum")
		})
		ui.Text(c, g.Title).FontSize(theme.Body + 0.5).FontWeight(pick(selected, 600, 500)).TextColor(t.Text).LineHeight(1.35).MaxLines(2).Ellipsis("…")
		if p := goal.Now(cat, g); p != "" {
			ui.Text(c, p).FontSize(theme.Caption + 0.5).TextColor(t.Muted).SingleLine().Ellipsis("…")
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Height(20).Children(func() {
			draftMark(c, t, cat, st, target)
			if p := goal.Progress(cat, g); p != "" {
				ui.Text(c, p).FontSize(theme.Caption - 0.5).TextColor(t.Faint).FontFeatures("tnum").SingleLine()
			}
			if g.Branch != "" {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icons.GitBranch).Size(11, 11).TextColor(t.Faint)
					ui.Text(c, g.Branch).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).SingleLine().Ellipsis("…").MaxWidth(200)
				})
			}
		})
	})
}

func targetKey(t runtime.SurfaceTarget) string { return string(t.Kind) + ":" + t.ID }

func draftKey(t runtime.SurfaceTarget, thread string) string { return targetKey(t) + "|" + thread }

// syncDraft keeps each draft where it was written. When the post or goal
// shown, or the thread answered, changes, the draft so far is put away
// under its place and the new place's draft comes back; coming back to a
// post or goal, the composer answers the thread it answered, if a draft
// waits there.
func (st *State) syncDraft(target runtime.SurfaceTarget) {
	if st.drafts == nil {
		st.drafts, st.replyBy = map[string]string{}, map[string]string{}
	}
	if st.draftAt != "" && !strings.HasPrefix(st.draftAt, targetKey(target)+"|") {
		st.stash()
		st.CardID, st.EditOp = "", ""
		thread := st.replyBy[targetKey(target)]
		st.ReplyTo = pick(st.drafts[draftKey(target, thread)] != "", thread, "")
	}
	at := draftKey(target, st.ReplyTo)
	if st.ReplyTo != "" {
		st.CardID = ""
	} else if st.CardID != "" {
		at += "card:" + st.CardID
	}
	if at == st.draftAt {
		return
	}
	st.stash()
	st.replyBy[targetKey(target)] = st.ReplyTo
	st.Draft, st.draftAt = st.drafts[at], at
}

func (st *State) stash() {
	if st.draftAt == "" {
		return
	}
	if strings.TrimSpace(st.Draft) != "" {
		st.drafts[st.draftAt] = st.Draft
	} else {
		delete(st.drafts, st.draftAt)
	}
}

// drafted reports whether an unsent draft waits for the thread of target
// ("" for a new comment) other than the one in the composer.
func (st *State) drafted(target runtime.SurfaceTarget, thread string) bool {
	k := draftKey(target, thread)
	return k != st.draftAt && st.drafts[k] != ""
}

// hasDrafts reports whether anything unsent waits on target.
func (st *State) hasDrafts(target runtime.SurfaceTarget) bool {
	if strings.HasPrefix(st.draftAt, targetKey(target)+"|") && strings.TrimSpace(st.Draft) != "" {
		return true
	}
	for k, v := range st.drafts {
		if v != "" && k != st.draftAt && strings.HasPrefix(k, targetKey(target)+"|") {
			return true
		}
	}
	return false
}

// do runs a change against the surfaces off the main thread, then reloads
// them; a failure shows as a toast on the next frame.
func do(store *runtime.Store, st *State, fn func(p runtime.SurfaceProvider) error) {
	p := store.Surfaces
	if p == nil {
		return
	}
	go func() {
		if err := fn(p); err != nil {
			key := pick(errors.Is(err, runtime.ErrNotDelivered), copy.FeedNotDelivered, copy.FeedFailed)
			store.Apply(func() { st.failed = key })
			if errors.Is(err, runtime.ErrNotDelivered) {
				store.RefreshSurfaces()
			}
			return
		}
		store.RefreshSurfaces()
	}()
}

func setDelivery(store *runtime.Store, st *State, id string, pinned, muted bool) {
	do(store, st, func(p runtime.SurfaceProvider) error { return p.SetDelivery(id, pinned, muted) })
}
