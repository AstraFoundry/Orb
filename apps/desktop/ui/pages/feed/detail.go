package feed

import (
	"strconv"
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

// readWidth is the measure of the document column.
const readWidth = 640

// stage is the detail column: the selected post or goal, its comments, and
// the composer under them.
func stage(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, st *State, props Props) {
	target := selection(store, st, props.Section)
	st.syncDraft(target)
	d, ok := store.Detail(target)
	var g runtime.GoalSummary
	if target.Kind == surface.Goal {
		g, _ = store.Goal(domain.GoalID(target.ID))
	}
	ui.Column(c).Grow(1).FillHeight().Children(func() {
		if !ok && g.Key == "" {
			ui.Column(c).Grow(1).FillWidth().Center().Children(func() {
				ui.Text(c, cat.Text(copy.FeedPick)).FontSize(theme.Body).TextColor(t.Faint)
			})
			return
		}
		r := &doc{c: c, t: t, cat: cat, store: store, st: st, props: props, d: d, target: target}
		ui.Scroll(c.Key("stage:" + target.ID)).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(26, 36, 36, 36).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(readWidth).Gap(16).Children(func() {
					if ok {
						r.header()
						r.body()
					} else {
						r.derived(g)
					}
					if g.Key != "" {
						r.branches(g)
						r.requests(g)
					}
					if ok {
						r.comments()
					}
				})
			})
		})
		if ok {
			r.composer()
		}
	})
}

// selection is the selected post or goal, or the list's first while
// nothing in it is selected.
func selection(store *runtime.Store, st *State, section Section) runtime.SurfaceTarget {
	if section == Goals {
		goals := store.Goals()
		for _, g := range goals {
			if st.Selected.Kind == surface.Goal && string(g.ID) == st.Selected.ID {
				return st.Selected
			}
		}
		if len(goals) == 0 {
			return runtime.SurfaceTarget{}
		}
		return runtime.GoalTarget(goals[0].ID)
	}
	list := posts(store, st.Filter)
	for _, p := range list {
		if p.SurfaceTarget == st.Selected {
			return st.Selected
		}
	}
	if len(list) == 0 {
		return runtime.SurfaceTarget{}
	}
	return list[0].SurfaceTarget
}

// doc renders one post or goal natively.
type doc struct {
	c      *ui.Context
	t      theme.Tokens
	cat    copy.Catalog
	store  *runtime.Store
	st     *State
	props  Props
	d      runtime.SurfaceDetail
	target runtime.SurfaceTarget
}

func (r *doc) header() {
	c, t, cat, d := r.c, r.t, r.cat, r.d
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
		if d.Kind == surface.Goal {
			key, color := goal.Status(t, d.Status)
			pill(c, t, func() { kit.Dot(c, color, 6) }, cat.Text(key), "", nil)
		} else {
			key, icon := post.Kind(d.PostKind)
			pill(c, t, func() { ui.Icon(c, icon).Size(12, 12).TextColor(t.Muted) }, cat.Text(key), "", nil)
			rankKey, rank := post.Rank(t, d.Rank)
			if d.Rank == domain.FeedBlocking {
				pill(c, t, func() { kit.Dot(c, rank, 6) }, cat.Text(rankKey), "", nil)
			}
			// The goal the post serves opens among the goals.
			if gd, ok := r.store.Detail(runtime.GoalTarget(d.GoalID)); ok && d.GoalID != "" {
				pill(c, t, func() { ui.Icon(c, icons.Target).Size(12, 12).TextColor(t.Muted) }, gd.Headline, "", func() {
					r.props.Navigate(goal.PathOf(d.GoalID))
				})
			}
		}
		ui.Box(c).Grow(1)
		if d.Kind == surface.Post && d.Delivery != nil {
			pinned, muted := d.Delivery.Pinned, d.Delivery.Muted
			kit.Ghost(c, t, pick(pinned, icons.PinOff, icons.Pin), cat.Text(pick(pinned, copy.FeedUnpin, copy.FeedPin))).
				OnClick(func() { setDelivery(r.store, r.st, d.ID, !pinned, muted) })
			kit.Ghost(c, t, pick(muted, icons.Bell, icons.BellOff), cat.Text(pick(muted, copy.FeedUnmute, copy.FeedMute))).
				OnClick(func() { setDelivery(r.store, r.st, d.ID, pinned, !muted) })
		}
	})
	ui.Text(c, d.Headline).Font(theme.DisplayFont).FontSize(theme.Display).FontWeight(400).LetterSpacing(-0.015).LineHeight(1.2).TextColor(t.Text)
	// How far a goal has come heads its branches, not the page.
	ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(-6, 0, 0, 0).Children(func() {
		ui.Text(c, kit.Since(cat, d.UpdatedAt)).Font(theme.MonoFont).FontSize(theme.Caption - 0.5).TextColor(t.Faint).FontFeatures("tnum")
	})
}

// pill is a quiet header pill; clickable when onClick is set, and then it
// goes elsewhere, as its arrow says.
func pill(c *ui.Context, t theme.Tokens, lead func(), label, tip string, onClick func()) {
	var e ui.Element
	if onClick != nil {
		e = ui.ButtonBase(c).Cursor(ui.CursorPointer).OnClick(onClick)
	} else {
		e = ui.Row(c)
	}
	e.Height(24).PaddingX(9).Gap(5).Radius(12).AlignItems(ui.Center).Background(t.FlatFace)
	if onClick != nil && e.Hovered() {
		e.Background(t.FlatHover)
	}
	if tip != "" {
		e.Tooltip(tip)
	}
	e.Children(func() {
		lead()
		ui.Text(c, label).FontSize(theme.Caption).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…").MaxWidth(220)
		if onClick != nil {
			ui.Icon(c, icons.ArrowUpRight).Size(11, 11).TextColor(t.Faint)
		}
	})
}

func (r *doc) body() {
	for _, b := range r.d.Document.Blocks {
		if b.Tag == "headline" {
			continue
		}
		r.block(r.c.Key(b.ID), b)
	}
}

// derived shows a goal orbd has no document for yet.
func (r *doc) derived(g runtime.GoalSummary) {
	c, t, cat := r.c, r.t, r.cat
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		key, color := goal.Status(t, g.Status)
		pill(c, t, func() { kit.Dot(c, color, 6) }, cat.Text(key), "", nil)
	})
	ui.Text(c, g.Title).Font(theme.DisplayFont).FontSize(theme.Display).FontWeight(400).LetterSpacing(-0.015).LineHeight(1.2).TextColor(t.Text)
}

// branches lists the goal's branch tasks as Orb split them: each with what
// it is doing, or what it came to, and its own branches under it.
func (r *doc) branches(g runtime.GoalSummary) {
	c, t, cat := r.c, r.t, r.cat
	ui.Column(c).FillWidth().Gap(8).Margin(8, 0, 0, 0).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.GoalBranches))
			if p := goal.Progress(cat, g); p != "" {
				ui.Text(c, p).FontSize(theme.Caption - 0.5).TextColor(t.Faint).FontFeatures("tnum")
			}
			ui.Box(c).Grow(1).Height(1).Background(t.Hairline)
		})
		rows := g.TaskRows()
		if len(rows) == 0 {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				goal.TaskMark(c, t, domain.GoalTaskRunning)
				ui.Text(c, cat.Text(copy.GoalPlanning)).FontSize(theme.Body).TextColor(t.Muted)
			})
			return
		}
		pace := goal.PaceOf(g, time.Now())
		r.pace(pace)
		kit.Rows(c, t, func() {
			for _, row := range rows {
				r.branch(c.Key(row.Task.ID), row, pace.Branches[row.Task.ID])
			}
		})
	})
}

// pace is the progress strip over the branches, as the shell draws it: one
// segment per state, sized by its branches, in the colors of the status
// marks, and the goal's estimate at its end while a branch runs.
func (r *doc) pace(p goal.Pace) {
	c, t, cat := r.c, r.t, r.cat
	if p.Total() == 0 {
		return
	}
	parts := []struct {
		n     int
		word  copy.Key
		color ui.Color
	}{
		{p.Done, copy.TaskDone, t.Success},
		{p.Running, copy.TaskRunning, t.Text},
		{p.Waiting, copy.GoalPaceWaiting, t.Border},
		{p.Failed, copy.TaskFailed, t.Danger},
	}
	var label []string
	for _, part := range parts {
		if part.n > 0 {
			label = append(label, cat.Text(part.word)+" "+strconv.Itoa(part.n))
		}
	}
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).Height(4).Gap(2).Radius(2).Clip().Background(t.FlatFace).Tooltip(strings.Join(label, " · ")).Children(func() {
			for i, part := range parts {
				if part.n > 0 {
					ui.Box(c.Key(i)).Grow(float32(part.n)).FillHeight().Background(part.color)
				}
			}
		})
		if left := goal.LeftText(cat, p.Left); left != "" {
			ui.Text(c, left).FontSize(theme.Caption).TextColor(t.Muted).FontFeatures("tnum").SingleLine().Tooltip(goal.LeftHint(cat, p.Left))
		}
	})
}

func (r *doc) branch(c *ui.Context, row runtime.TaskRow, left goal.Estimate) {
	t, cat, task := r.t, r.cat, row.Task
	ui.Row(c).FillWidth().Padding(10, 14, 10, 14+float32(18*min(row.Depth, 3))).Gap(10).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Margin(2, 0, 0, 0).Children(func() { goal.TaskMark(c, t, task.Status) })
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			ui.Text(c, task.Title).FontSize(theme.Body).FontWeight(500).TextColor(pick(task.Status == domain.GoalTaskCancelled, t.Faint, t.Text)).
				LineHeight(1.4).MaxLines(2).Ellipsis("…")
			if line := goal.Line(cat, row); line != "" {
				ui.Text(c, line).FontSize(theme.Caption + 0.5).TextColor(t.Muted).LineHeight(1.45).MaxLines(3).Ellipsis("…")
			}
		})
		ui.Column(c).AlignItems(ui.End).Gap(2).Children(func() {
			ui.Text(c, cat.Text(goal.TaskWord(task.Status))).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
			if text := goal.LeftText(cat, left); text != "" {
				ui.Text(c, text).FontSize(theme.Caption - 0.5).TextColor(t.Muted).FontFeatures("tnum").SingleLine().Tooltip(goal.LeftHint(cat, left))
			}
			if attempt := goal.Attempt(cat, task); attempt != "" {
				ui.Text(c, attempt).FontSize(theme.Caption - 0.5).TextColor(t.Faint).FontFeatures("tnum").SingleLine()
			}
		})
	})
}

// requests are what the user asked that Orb folded into the goal.
func (r *doc) requests(g runtime.GoalSummary) {
	if len(g.Requests) == 0 {
		return
	}
	c, t, cat := r.c, r.t, r.cat
	ui.Column(c).FillWidth().Gap(8).Margin(8, 0, 0, 0).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			kit.SectionTitle(c, t, cat.Text(copy.GoalRequests))
			ui.Box(c).Grow(1).Height(1).Background(t.Hairline)
		})
		for i, q := range g.Requests {
			ui.Row(c.Key(i)).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
				ui.Text(c, "“"+q.Text+"”").FontSize(theme.Body).TextColor(t.Text).LineHeight(1.5).Grow(1).MaxLines(3).Ellipsis("…")
				if !q.At.IsZero() {
					ui.Text(c, kit.Since(cat, q.At)).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).FontFeatures("tnum")
				}
			})
		}
	})
}

// block renders one LiteXML block.
func (r *doc) block(c *ui.Context, b surface.Block) {
	t := r.t
	switch b.Tag {
	case "why":
		// The lead line: text, never marked by a bar or a wash.
		ui.Row(c).FillWidth().Children(func() {
			r.rich(c, b, theme.Lead-1, t.Text).Grow(1).LineHeight(1.5)
		})
	case "takeaways":
		ui.Column(c).FillWidth().Gap(7).Padding(12, 14).Radius(theme.RadiusCard - 4).Background(t.FlatFace).Children(func() {
			for _, li := range b.Children {
				ui.Row(c.Key(li.ID)).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Size(5, 5).Radius(2.5).Background(t.Text).Margin(7, 0, 0, 0)
					r.rich(c, li, theme.Body, t.Text).Grow(1).LineHeight(1.5)
				})
			}
		})
	case "section":
		ui.Column(c).FillWidth().Gap(10).Margin(6, 0, 0, 0).Children(func() {
			if title := b.Attrs["title"]; title != "" {
				ui.Text(c, title).FontSize(theme.Heading).FontWeight(600).TextColor(t.Text)
			}
			r.children(c, b)
		})
	case "p":
		r.paragraph(c, b)
	case "ul", "ol":
		ui.Column(c).FillWidth().Gap(5).Children(func() {
			for i, li := range b.Children {
				ui.Row(c.Key(li.ID)).FillWidth().Gap(8).AlignItems(ui.Start).Children(func() {
					marker := "•"
					if b.Tag == "ol" {
						marker = strconv.Itoa(i+1) + "."
					}
					ui.Text(c, marker).FontSize(theme.Body).TextColor(t.Muted).FontFeatures("tnum").Width(14)
					ui.Column(c).Grow(1).Gap(4).Children(func() {
						r.rich(c, li, theme.Body, t.Text).LineHeight(1.55)
						r.nested(c, li)
					})
				})
			}
		})
	case "table":
		r.table(c, b)
	case "codeblock":
		r.code(c, b.Attrs["lang"], b.Text, icons.Code)
	case "mermaid":
		r.code(c, "mermaid", strings.TrimSpace(b.Text), icons.Workflow)
	case "chart":
		chart(c, t, r.cat, b.Text)
	case "diff":
		r.diff(c, b)
	case "img":
		kit.Chip(c, t, icons.File, pick(b.Attrs["alt"] != "", b.Attrs["alt"], b.Attrs["src"]), nil)
	case "dynamic":
		kit.Chip(c, t, icons.AppWindow, pick(b.Attrs["title"] != "", b.Attrs["title"], b.Attrs["src"]), nil)
	case "alert":
		color := map[string]ui.Color{"warning": t.Warning, "danger": t.Danger, "success": t.Success}[b.Attrs["type"]]
		if color == (ui.Color{}) {
			color = t.Info
		}
		ui.Row(c).FillWidth().Gap(10).Padding(10, 12).Radius(theme.RadiusCard - 4).Background(t.FlatFace).AlignItems(ui.Start).Children(func() {
			ui.Icon(c, icons.Info).Size(15, 15).TextColor(color).Margin(2, 0, 0, 0)
			r.rich(c, b, theme.Body, t.Text).Grow(1).LineHeight(1.5)
		})
	case "details":
		r.details(c, b)
	case "steps":
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			for i, step := range b.Children {
				ui.Row(c.Key(step.ID)).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Size(22, 22).Radius(11).Center().Border(1, t.Border).Children(func() {
						ui.Text(c, strconv.Itoa(i+1)).Font(theme.MonoFont).FontSize(theme.Caption - 0.5).TextColor(t.Muted)
					})
					ui.Column(c).Grow(1).Gap(3).Margin(2, 0, 0, 0).Children(func() {
						if title := step.Attrs["title"]; title != "" {
							ui.Text(c, title).FontSize(theme.Body).FontWeight(600).TextColor(t.Text)
						}
						r.rich(c, step, theme.Body, t.Muted).LineHeight(1.5)
					})
				})
			}
		})
	case "ask":
		r.ask(c, b)
	case "evidence":
		r.evidence(c, evidenceRefs(b))
	default:
		r.paragraph(c, b)
	}
}

func (r *doc) children(c *ui.Context, b surface.Block) {
	for _, child := range b.Children {
		r.block(c.Key(child.ID), child)
	}
}

// nested renders the block children of a list item.
func (r *doc) nested(c *ui.Context, b surface.Block) {
	for _, child := range b.Children {
		if !inline[child.Tag] {
			r.block(c.Key(child.ID), child)
		}
	}
}

var inline = map[string]bool{"b": true, "i": true, "u": true, "s": true, "code": true, "a": true, "br": true, "evidence": true}

// markdownBody reports whether a paragraph is bare text, which is Markdown
// as its author wrote it (the composer keeps an event's text verbatim).
// LiteXML inline markup keeps its own rendering.
func markdownBody(b surface.Block) bool {
	return b.Tag == "p" && len(b.Children) == 0
}

// paragraph is rich text, with the evidence it cites as pills under it.
func (r *doc) paragraph(c *ui.Context, b surface.Block) {
	if markdownBody(b) {
		ui.Column(c).FillWidth().Children(func() {
			kit.Markdown(c, r.t, b.Text, theme.Body+0.5, false, false)
		})
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		r.rich(c, b, theme.Body+0.5, r.t.Text).LineHeight(1.6)
		var refs []domain.EvidenceRef
		for _, child := range b.Children {
			if child.Tag == "evidence" {
				refs = append(refs, evidenceRefs(child)...)
			}
		}
		if len(refs) > 0 {
			r.evidence(c, refs)
		}
	})
}

// rich is a block's own text with its inline children styled.
func (r *doc) rich(c *ui.Context, b surface.Block, size float32, color ui.Color) ui.Element {
	base := ui.Span{Font: theme.TextFont, Size: size, Color: color}
	var spans []ui.Span
	r.spans(b, base, &spans, true)
	if len(spans) == 0 {
		spans = append(spans, ui.Span{Text: "", Size: size})
	}
	return ui.RichText(c, spans...)
}

func (r *doc) spans(b surface.Block, s ui.Span, out *[]ui.Span, root bool) {
	t := r.t
	if !root {
		switch b.Tag {
		case "b":
			s.Weight = 600
		case "i":
			s.Italic = true
		case "u":
			s.Underline = true
		case "s":
			s.Strikethrough = true
		case "code":
			s.Font, s.Size, s.Background, s.Radius, s.PaddingX = theme.MonoFont, s.Size-1.5, t.Subtle, 3, 3
		case "a":
			s.Color, s.Underline = t.AccentInk, true
		case "br":
			*out = append(*out, ui.Span{Text: "\n", Size: s.Size})
		default:
			if !inline[b.Tag] {
				return
			}
		}
	}
	if b.Tag != "evidence" {
		if text := collapse(b.Text); text != "" {
			span := s
			span.Text = text
			*out = append(*out, span)
		}
		for _, child := range b.Children {
			if inline[child.Tag] {
				r.spans(child, s, out, false)
			}
		}
	}
	if !root {
		if tail := collapse(b.Tail); tail != "" {
			*out = append(*out, ui.Span{Text: tail, Font: theme.TextFont, Size: r.baseSize(s), Color: r.baseColor(s)})
		}
	}
}

// The tail of an inline element returns to its parent's style; spans keep
// only the root's size and color, so restore those.
func (r *doc) baseSize(s ui.Span) float32 {
	if s.Font == theme.MonoFont {
		return s.Size + 1.5
	}
	return s.Size
}

func (r *doc) baseColor(s ui.Span) ui.Color {
	if s.Color == r.t.AccentInk {
		return r.t.Text
	}
	return s.Color
}

// collapse joins whitespace runs but keeps the edge spaces between spans.
func collapse(s string) string {
	if s == "" {
		return ""
	}
	inner := strings.Join(strings.Fields(s), " ")
	if inner == "" {
		return " "
	}
	if strings.TrimLeft(s[:1], " \t\n") == "" {
		inner = " " + inner
	}
	if strings.TrimRight(s[len(s)-1:], " \t\n") == "" {
		inner += " "
	}
	return inner
}

func (r *doc) table(c *ui.Context, b surface.Block) {
	t := r.t
	kit.Card(c, t).FillWidth().Clip().Dividers(1, t.Hairline).Children(func() {
		for i, tr := range b.Children {
			ui.Row(c.Key(tr.ID)).FillWidth().PaddingX(12).PaddingY(8).Gap(12).AlignItems(ui.Start).Background(pick(i == 0, t.FlatFace, ui.Transparent)).Children(func() {
				for _, cell := range tr.Children {
					head := cell.Tag == "th"
					e := r.rich(c.Key(cell.ID), cell, pick(head, float32(theme.Caption+0.5), float32(theme.Body)), pick(head, t.Muted, t.Text))
					e.Grow(1).Basis(0).LineHeight(1.45)
					if head {
						e.FontWeight(600)
					}
				}
			})
		}
	})
}

func (r *doc) code(c *ui.Context, lang, text string, icon *ui.SVG) {
	t := r.t
	ui.Column(c).FillWidth().Radius(theme.RadiusCard - 4).Background(t.FlatFace).Clip().Children(func() {
		ui.Row(c).FillWidth().Height(30).PaddingStart(12).PaddingEnd(4).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).Size(12, 12).TextColor(t.Faint)
			ui.Text(c, lang).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Faint).Grow(1)
			kit.Ghost(c, t, icons.Copy, r.cat.Text(copy.FeedCopy)).Size(24, 24).OnClick(func() {
				c.Services().WriteClipboard(text)
				c.AddToast(ui.Toast{ID: "copied", Title: r.cat.Text(copy.FeedCopied), Type: "success"})
			})
		})
		ui.Box(c).Height(1).FillWidth().Background(t.Hairline)
		ui.Text(c, text).Font(theme.MonoFont).FontSize(theme.Caption).LineHeight(1.6).TextColor(t.Text).Padding(10, 12, 12, 12)
	})
}

func (r *doc) diff(c *ui.Context, b surface.Block) {
	t := r.t
	added, _ := strconv.Atoi(b.Attrs["added"])
	removed, _ := strconv.Atoi(b.Attrs["removed"])
	files, _ := strconv.Atoi(b.Attrs["files"])
	tip := strings.Trim(b.Attrs["branch"]+" · "+b.Attrs["worktree"], " ·")
	ui.Row(c).Children(func() {
		e := ui.Row(c).Height(28).PaddingX(11).Gap(8).Radius(14).AlignItems(ui.Center).Border(1, t.Border)
		if tip != "" {
			e.Tooltip(tip)
		}
		e.Children(func() {
			ui.Icon(c, icons.FileDiff).Size(13, 13).TextColor(t.Muted)
			ui.Text(c, "+"+strconv.Itoa(added)).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Success)
			ui.Text(c, "−"+strconv.Itoa(removed)).Font(theme.MonoFont).FontSize(theme.Caption).TextColor(t.Danger)
			if files > 0 {
				ui.Text(c, post.Files(r.cat, files)).FontSize(theme.Caption).TextColor(t.Muted)
			}
			if branch := b.Attrs["branch"]; branch != "" {
				ui.Icon(c, icons.GitBranch).Size(12, 12).TextColor(t.Faint)
				ui.Text(c, branch).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Muted).SingleLine().Ellipsis("…").MaxWidth(240)
			}
		})
	})
}

func (r *doc) details(c *ui.Context, b surface.Block) {
	t := r.t
	if r.st.open == nil {
		r.st.open = map[string]bool{}
	}
	key := r.target.ID + "/" + b.ID
	open, set := r.st.open[key]
	if !set {
		open = b.Attrs["open"] == "true"
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		e := ui.ButtonBase(c).AlignSelf(ui.Start).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() { r.st.open[key] = !open })
		e.Children(func() {
			ui.Icon(c, pick(open, icons.ChevronDown, icons.ChevronRight)).Size(13, 13).TextColor(t.Muted)
			ui.Text(c, b.Attrs["summary"]).FontSize(theme.Body).FontWeight(500).TextColor(pick(e.Hovered(), t.Text, t.Muted))
		})
		if open {
			ui.Column(c).FillWidth().Gap(8).PaddingStart(19).Children(func() { r.children(c, b) })
		}
	})
}

// ask is a question with its options as chips; once answered, the choice
// stays marked and the chips stop taking clicks.
func (r *doc) ask(c *ui.Context, b surface.Block) {
	t, cat := r.t, r.cat
	answer, answered := r.d.Answers[b.ID]
	kit.Card(c, t).FillWidth().Padding(14).Gap(10).Children(func() {
		if q := collapse(b.Text); strings.TrimSpace(q) != "" {
			ui.Text(c, strings.TrimSpace(q)).FontSize(theme.Body).FontWeight(500).TextColor(t.Text)
		}
		ui.Row(c).FillWidth().Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			for _, opt := range b.Children {
				if opt.Tag != "option" {
					continue
				}
				value := opt.Attrs["value"]
				chosen := answered && answer.Value == value
				recommended := b.Attrs["recommend"] == value
				label := strings.TrimSpace(collapse(opt.Text))
				var e ui.Element
				if answered {
					e = ui.Row(c.Key(opt.ID))
				} else {
					e = ui.ButtonBase(c.Key(opt.ID)).Cursor(ui.CursorPointer).OnClick(func() {
						kind, id := r.target.Kind, r.target.ID
						do(r.store, r.st, func(p runtime.SurfaceProvider) error { return p.PostAnswer(kind, id, b.ID, value) })
					})
				}
				e.Height(30).PaddingX(13).Gap(6).Radius(15).AlignItems(ui.Center)
				switch {
				case chosen:
					e.Background(t.Text).TextColor(t.Canvas)
				case answered:
					e.Border(1, t.Hairline).TextColor(t.Faint)
				case e.Hovered():
					e.Background(t.FlatHover).TextColor(t.Text)
				default:
					e.Background(t.FlatFace).TextColor(t.Text)
				}
				if recommended && !answered {
					e.Tooltip(cat.Text(copy.FeedRecommended))
				}
				e.Children(func() {
					if chosen {
						ui.Icon(c, icons.Check).Size(13, 13)
					} else if recommended && !answered {
						ui.Box(c).Size(5, 5).Radius(2.5).Background(t.Text)
					}
					ui.Text(c, label).FontSize(theme.Body).FontWeight(500).SingleLine()
				})
			}
			if answered {
				ui.Box(c).Grow(1)
				ui.Text(c, cat.Text(copy.FeedAnswered)).FontSize(theme.Caption).TextColor(t.Faint)
			}
		})
	})
}

// evidenceRefs reads an evidence block: its own pointer or its refs.
func evidenceRefs(b surface.Block) []domain.EvidenceRef {
	read := func(b surface.Block) (domain.EvidenceRef, bool) {
		if b.Attrs["session"] == "" {
			return domain.EvidenceRef{}, false
		}
		ref := domain.EvidenceRef{GoalID: domain.GoalID(b.Attrs["goal"]), SessionID: domain.SessionID(b.Attrs["session"])}
		lo, hi, _ := strings.Cut(b.Attrs["seq"], "-")
		ref.EntryStart, _ = strconv.Atoi(lo)
		ref.EntryEnd = ref.EntryStart
		if hi != "" {
			ref.EntryEnd, _ = strconv.Atoi(hi)
		}
		for _, f := range strings.Split(b.Attrs["files"], ",") {
			if f = strings.TrimSpace(f); f != "" {
				ref.FilePaths = append(ref.FilePaths, f)
			}
		}
		return ref, true
	}
	var out []domain.EvidenceRef
	if ref, ok := read(b); ok {
		out = append(out, ref)
	}
	for _, child := range b.Children {
		if ref, ok := read(child); ok {
			out = append(out, ref)
		}
	}
	return out
}

// evidence is a row of pills, one for each piece of work a claim rests on:
// the branch that did it and the files it touched, in plain sight. A pill
// opens the goal the branch serves only from another page; on that goal's
// own page, where the branch is listed, it is a plain label.
func (r *doc) evidence(c *ui.Context, refs []domain.EvidenceRef) {
	ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
		for i, ref := range refs {
			evidencePill(c.Key(i), r.t, r.store, r.cat, ref, r.target, r.props.Navigate)
		}
	})
}

func evidencePill(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, ref domain.EvidenceRef, here runtime.SurfaceTarget, navigate func(string)) {
	title, path := cat.Text(copy.AppName), ""
	if g, task, ok := store.GoalOfSession(ref.SessionID); ok {
		title = g.Title
		if task.Title != "" {
			title = task.Title
		}
		if here != runtime.GoalTarget(g.ID) {
			path = goal.Path(g)
		}
	}
	files := evidenceFiles(cat, ref.FilePaths)
	label := title
	if files != "" {
		label += " · " + files
	}
	var e ui.Element
	if path != "" {
		e = ui.ButtonBase(c).Cursor(ui.CursorPointer).OnClick(func() { navigate(path) })
		if e.Hovered() {
			e.Background(t.FlatFace)
		}
	} else {
		e = ui.Row(c)
	}
	e.Height(24).PaddingX(9).Gap(6).Radius(12).AlignItems(ui.Center).Border(1, t.Border).Label(label)
	e.Children(func() {
		ui.Icon(c, icons.GitBranch).Size(11, 11).TextColor(t.Faint)
		ui.Text(c, title).FontSize(theme.Caption).TextColor(t.Text).SingleLine().Ellipsis("…").MaxWidth(220)
		if files != "" {
			ui.Text(c, "·").FontSize(theme.Caption).TextColor(t.Faint)
			ui.Text(c, files).Font(theme.MonoFont).FontSize(theme.Caption - 1).TextColor(t.Muted).SingleLine().Ellipsis("…").MaxWidth(220)
		}
		if path != "" {
			ui.Icon(c, icons.ArrowUpRight).Size(11, 11).TextColor(t.Faint)
		}
	})
}

// evidenceFiles names the files a piece of work touched: the first by its
// path, then how many more.
func evidenceFiles(cat copy.Catalog, paths []string) string {
	switch len(paths) {
	case 0:
		return ""
	case 1:
		return paths[0]
	}
	return paths[0] + " " + cat.Format(copy.FeedMoreFilesN, len(paths)-1)
}

func (r *doc) askReview() {
	kind, id, parent := r.target.Kind, r.target.ID, r.st.ReplyTo
	text := strings.TrimSpace(r.st.Draft)
	if text == "" {
		text = r.cat.Text(copy.FeedReviewAsk)
	}
	r.st.Draft, r.st.ReplyTo = "", ""
	do(r.store, r.st, func(p runtime.SurfaceProvider) error { return p.AskReview(kind, id, parent, text) })
}
