// Package session is the page of one session on a mounted agent: its plan,
// its timeline as it streams (messages, thoughts, tool calls with their
// edits, permission questions), and a composer to talk to the agent
// directly.
package session

import (
	"math"
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/entities/agent"
	ses "orb.local/desktop/ui/entities/session"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
	"orb.local/desktop/ui/widgets/composer"
	"orb.local/desktop/ui/widgets/orb"
)

// State is the page's own state, one per session.
type State struct {
	Scroll   ui.ScrollState
	Composer composer.State
	open     map[string]bool // expanded tool calls, thoughts and files
	read     domain.SessionID
	present  string
	viewH    float32
	nowH     float32
	lastY    float32
	movedAt  time.Time
	free     bool // the user scrolled away from the present
}

// Render draws the session page for id. It opens on the present — what the
// agent waits on, its plan, what it is doing or what it produced, the files
// it changed — and keeps the full log above, for scrolling up into.
func Render(c *ui.Context, t theme.Tokens, store *runtime.Store, id domain.SessionID, st *State) {
	cat := store.Copy()
	var s domain.Session
	found := false
	for _, x := range store.State.Sessions {
		if x.ID == id {
			s, found = x, true
		}
	}
	if st.open == nil {
		st.open = map[string]bool{}
	}
	if !found {
		ui.Column(c).Fill().Center().Children(func() {
			kit.EmptyNote(c, t, cat.Text(copy.SessionNotFound), "")
		})
		return
	}
	if st.read != id || s.Unread > 0 {
		st.read = id
		go store.Orb.MarkRead(id)
	}
	entries := store.Orb.Timeline(id)
	name := agent.Name(store.State.Agents, s.AgentID)

	// Glide to the present when it changes, and back to it after a while
	// spent reading the log.
	now := c.Now()
	key := string(s.Status) + itoa(len(entries))
	if s.Pending != nil {
		key += s.Pending.ID
	}
	// The view stays pinned to the present until the user scrolls away
	// from it; a new present, or a while left alone, pins it again.
	if st.Scroll.Y != st.lastY && !st.Scroll.Scrolling() {
		st.free = st.Scroll.Y < st.Scroll.MaxY-2
		st.movedAt = now
	}
	st.lastY = st.Scroll.Y
	switch {
	case key != st.present:
		st.present, st.free = key, false
	case st.free && now.Sub(st.movedAt) > 20*time.Second:
		st.free = false
	case st.free:
		c.After(20 * time.Second)
	}
	if !st.free && !st.Scroll.Scrolling() {
		st.Scroll.Y = math.MaxFloat32
	}

	ui.Column(c).Fill().Children(func() {
		header(c, t, store, cat, s, name)
		ui.Box(c).Height(1).FillWidth().Background(t.Border)
		scroll := ui.Scroll(c).TrackScroll(&st.Scroll).Grow(1).FillWidth()
		if b := scroll.Bounds(); b.H > 0 {
			st.viewH = b.H
		}
		scroll.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: ui.RGBA(0, 0, 0, 0), At: 0}, {Color: ui.RGBA(0, 0, 0, 1), At: 0.08}, {Color: ui.RGBA(0, 0, 0, 1), At: 1},
		}})
		scroll.Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(760).PaddingX(theme.Gutter + 8).Children(func() {
					// The log, above the present.
					ui.Column(c.Key("log")).FillWidth().Gap(16).Padding(28, 0, 36, 0).Opacity(0.85).Children(func() {
						for _, e := range entries {
							entry(c.Key(e.Seq), t, store, cat, s, e, false, st)
						}
					})
					nowBlock := ui.Column(c.Key("present")).FillWidth().Gap(16).Padding(24, 0, 24, 0)
					nowBlock.Children(func() { present(c, t, store, cat, s, entries, st) })
					if b := nowBlock.Bounds(); b.H > 0 {
						st.nowH = b.H
					}
					ui.Box(c.Key("room")).Height(max(0, st.viewH-st.nowH))
				})
			})
		})
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(0, theme.Gutter, 20, theme.Gutter).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(760).PaddingX(8).Children(func() {
				composer.Render(c.Key(id), t, cat, &st.Composer, composer.Props{
					NoMic:       true,
					Phase:       domain.VoiceListening,
					Placeholder: cat.Format(copy.SessionMessage, name),
					OnSend:      func(text string) { _ = store.Orb.Prompt(id, text) },
				})
			})
		})
	})
}

// present is the session as it stands: the question it waits on, its plan,
// what it is doing now or its last word, and the files it changed.
func present(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, s domain.Session, entries []domain.Entry, st *State) {
	if s.Status == domain.SessionWaiting && s.Pending != nil {
		for i := len(entries) - 1; i >= 0; i-- {
			if e := entries[i]; e.Kind == domain.EntryPermission && e.Permission != nil && e.Permission.ID == s.Pending.ID {
				permission(c.Key("ask"), t, store, cat, s, e, false)
				break
			}
		}
	}
	if len(s.Plan) > 0 {
		plan(c.Key("plan"), t, cat, s.Plan)
	}
	if s.Status == domain.SessionFailed && s.Problem != "" {
		ui.Row(c.Key("failed")).Gap(8).AlignItems(ui.Start).Transition(kit.Enter).Children(func() {
			ui.Icon(c, icons.CircleAlert).Size(15, 15).TextColor(t.Danger).Margin(2, 0, 0, 0)
			ui.Text(c, s.Problem).FontSize(theme.Body + 1).TextColor(t.Text).LineHeight(1.5).Grow(1)
		})
	}
	working := s.Status == domain.SessionWorking || s.Status == domain.SessionStarting
	// What it is doing: the tools still running, newest last.
	if working {
		for _, e := range entries {
			if e.Kind == domain.EntryTool && e.Tool != nil && (e.Tool.Status == domain.ToolPending || e.Tool.Status == domain.ToolInProgress) {
				tool(c.Key("now"+e.Tool.ID), t, cat, *e.Tool, st)
			}
		}
	}
	// Its last word: the final agent message of the latest turn.
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Kind == domain.EntryUser {
			break
		}
		if e.Kind == domain.EntryAgent && e.Text != "" {
			ui.Column(c.Key("word")).FillWidth().Transition(kit.Enter).Children(func() {
				kit.Markdown(c, t, e.Text, theme.Body+2, false, working)
			})
			break
		}
	}
	files(c.Key("files"), t, cat, entries, st)
}

// files lists every file the session changed, with its lines added and
// removed, each opening its edits.
func files(c *ui.Context, t theme.Tokens, cat copy.Catalog, entries []domain.Entry, st *State) {
	type change struct {
		path     string
		add, del int
		diffs    []domain.FileDiff
	}
	var order []string
	byPath := map[string]*change{}
	for _, e := range entries {
		if e.Kind != domain.EntryTool || e.Tool == nil {
			continue
		}
		for _, d := range e.Tool.Diffs {
			ch := byPath[d.Path]
			if ch == nil {
				ch = &change{path: d.Path}
				byPath[d.Path] = ch
				order = append(order, d.Path)
			}
			a, r := diffStat(d)
			ch.add += a
			ch.del += r
			ch.diffs = append(ch.diffs, d)
		}
	}
	if len(order) == 0 {
		return
	}
	kit.Card(c, t).Clip().Dividers(1, t.Hairline).Transition(kit.Enter).Children(func() {
		for _, p := range order {
			ch := byPath[p]
			key := "file" + p
			open := st.open[key]
			head := ui.ButtonBase(c.Key(p)).FillWidth().Height(38).PaddingX(14).Gap(10).AlignItems(ui.Center).Cursor(ui.CursorPointer).
				OnClick(func() { st.open[key] = !open })
			if head.Hovered() {
				head.Background(t.FlatFace)
			}
			head.Children(func() {
				ui.Icon(c, icons.FileDiff).Size(14, 14).TextColor(t.Muted)
				ui.Text(c, ch.path).Font(theme.MonoFont).FontSize(theme.Caption + 0.5).TextColor(t.Text).SingleLine().Ellipsis("…").Grow(1)
				ui.Text(c, "+"+itoa(ch.add)).FontSize(theme.Caption).TextColor(t.Success).FontFeatures("tnum")
				ui.Text(c, "−"+itoa(ch.del)).FontSize(theme.Caption).TextColor(t.Danger).FontFeatures("tnum")
				ui.Icon(c, pickIcon(open, icons.ChevronDown, icons.ChevronRight)).Size(13, 13).TextColor(t.Faint)
			})
			if open {
				ui.Column(c.Key(p+"/d")).FillWidth().Padding(0, 10, 10, 10).Gap(8).Children(func() {
					for i, d := range ch.diffs {
						diff(c.Key(i), t, d)
					}
				})
			}
		}
	})
}

func header(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, s domain.Session, name string) {
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	ui.Row(c).Height(top+44).FillWidth().Padding(top-12, theme.Gutter, 12, theme.Gutter).Gap(12).AlignItems(ui.Center).DragWindow().Children(func() {
		agent.Tile(c, t, s.AgentID, 32)
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, s.Title).FontSize(theme.Heading + 1).FontWeight(600).TextColor(t.Text).SingleLine().Ellipsis("…")
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, name).FontSize(theme.Caption + 0.5).TextColor(t.Muted)
				if s.Cwd != "" {
					ui.Text(c, "·").FontSize(theme.Caption).TextColor(t.Faint)
					ui.Text(c, s.Cwd).FontSize(theme.Caption + 0.5).TextColor(t.Faint).Font(theme.MonoFont).SingleLine().Ellipsis("…")
				}
			})
		})
		key, _ := ses.Status(t, s.Status)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ses.Mark(c, t, s)
			ui.Text(c, cat.Text(key)).FontSize(theme.Body).TextColor(t.Text)
		})
		if s.Status == domain.SessionWorking || s.Status == domain.SessionWaiting {
			kit.Ghost(c, t, icons.Square, cat.Text(copy.SessionCancel)).OnClick(func() { _ = store.Orb.Cancel(s.ID) })
		}
		voice := store.State.Voice.Phase
		orb.Figure(c, t, orb.Props{
			Size: 28, Compact: true, Phase: voice, Levels: store.Orb.Levels,
			Label:    cat.Text(copy.OrbToggleListen),
			OnToggle: func() { store.Orb.Listen(voice == domain.VoiceOff || voice == "") },
		}).Tooltip(cat.Text(phaseKey(voice)))
	})
}

func phaseKey(p domain.VoicePhase) copy.Key {
	switch p {
	case domain.VoiceListening:
		return copy.PhaseListening
	case domain.VoiceHearing:
		return copy.PhaseHearing
	case domain.VoiceThinking:
		return copy.PhaseThinking
	case domain.VoiceSpeaking:
		return copy.PhaseSpeaking
	}
	return copy.PhaseOff
}

func plan(c *ui.Context, t theme.Tokens, cat copy.Catalog, steps []domain.PlanStep) {
	done := 0
	for _, s := range steps {
		if s.Status == domain.PlanCompleted {
			done++
		}
	}
	kit.Card(c, t).Padding(14, 16).Gap(8).Transition(kit.Enter).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icons.ListChecks).Size(14, 14).TextColor(t.Muted)
			kit.SectionTitle(c, t, cat.Text(copy.SessionPlan)).Grow(1)
			ui.Text(c, itoa(done)+"/"+itoa(len(steps))).FontSize(theme.Caption).TextColor(t.Faint).FontFeatures("tnum")
		})
		for i, s := range steps {
			ui.Row(c.Key(i)).Gap(10).AlignItems(ui.Start).Children(func() {
				box := ui.Box(c).Size(16, 16).Margin(2, 0, 0, 0).Radius(5).Center()
				switch s.Status {
				case domain.PlanCompleted:
					box.Background(t.Text).TextColor(t.Canvas).Children(func() { ui.Icon(c, icons.Check).Size(11, 11) })
				case domain.PlanInProgress:
					box.Border(1.5, t.Text).Children(func() { kit.Dot(c, t.Text, 6) })
				default:
					box.Border(1.5, t.Border)
				}
				color := t.Text
				if s.Status == domain.PlanCompleted {
					color = t.Muted
				}
				ui.Text(c, s.Text).FontSize(theme.Body).TextColor(color).LineHeight(1.45).Grow(1)
			})
		}
	})
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

func entry(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, s domain.Session, e domain.Entry, last bool, st *State) {
	switch e.Kind {
	case domain.EntryUser:
		ui.Column(c).FillWidth().AlignItems(ui.End).Gap(4).Transition(kit.Enter).Children(func() {
			if e.By == "orb" {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(t.OrbLit)
					ui.Text(c, cat.Text(copy.SessionByOrb)).FontSize(theme.Caption).TextColor(t.Muted)
				})
			}
			ui.Column(c).MaxWidthPercent(82).Padding(10, 14).Radius(16).Background(t.FlatFace).Children(func() {
				ui.Text(c, e.Text).FontSize(theme.Body + 1).TextColor(t.Text).LineHeight(1.5).Selectable()
			})
		})
	case domain.EntryAgent:
		ui.Column(c).FillWidth().Transition(kit.Enter).Children(func() {
			kit.Markdown(c, t, e.Text, theme.Body+1, false, last && s.Status == domain.SessionWorking)
		})
	case domain.EntryThought:
		key := "th" + itoa(e.Seq)
		open := st.open[key]
		ui.Column(c).FillWidth().Gap(6).Transition(kit.Enter).Children(func() {
			ui.ButtonBase(c).AlignSelf(ui.Start).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).OnClick(func() { st.open[key] = !open }).Children(func() {
				ui.Icon(c, icons.Brain).Size(13, 13).TextColor(t.Faint)
				ui.Text(c, cat.Text(copy.SessionThought)).FontSize(theme.Caption + 0.5).TextColor(t.Faint)
				ui.Icon(c, pickIcon(open, icons.ChevronDown, icons.ChevronRight)).Size(12, 12).TextColor(t.Faint)
			})
			text := ui.Text(c, e.Text).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.5).PaddingStart(19)
			if !open {
				text.MaxLines(2).Ellipsis("…")
			}
		})
	case domain.EntryTool:
		if e.Tool != nil {
			tool(c, t, cat, *e.Tool, st)
		}
	case domain.EntryPermission:
		if e.Permission != nil {
			permission(c, t, store, cat, s, e, true)
		}
	case domain.EntryStatus:
		label := statusLabel(cat, e.Text)
		if label == "" {
			return
		}
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Transition(kit.Enter).Children(func() {
			ui.Box(c).Height(1).Grow(1).Background(t.Border)
			ui.Text(c, label).FontSize(theme.Caption).TextColor(t.Faint)
			ui.Box(c).Height(1).Grow(1).Background(t.Border)
		})
	}
}

func statusLabel(cat copy.Catalog, reason string) string {
	switch reason {
	case "end_turn":
		return cat.Text(copy.SessionIdle)
	case "cancelled":
		return cat.Text(copy.SessionCancel)
	case "":
		return ""
	}
	if strings.HasPrefix(reason, "title:") {
		return ""
	}
	return reason
}

func pickIcon(cond bool, a, b *ui.SVG) *ui.SVG {
	if cond {
		return a
	}
	return b
}

func toolIcon(kind string) *ui.SVG {
	switch kind {
	case "read":
		return icons.File
	case "edit", "move":
		return icons.Pencil
	case "delete":
		return icons.Trash
	case "search":
		return icons.Search
	case "execute":
		return icons.Terminal
	case "fetch":
		return icons.Globe
	case "think":
		return icons.Brain
	}
	return icons.CircleDot
}

func tool(c *ui.Context, t theme.Tokens, cat copy.Catalog, call domain.ToolCall, st *State) {
	key := "tool" + call.ID
	open := st.open[key]
	expandable := call.Output != "" || len(call.Diffs) > 0
	ui.Column(c).FillWidth().Gap(8).Transition(kit.Enter).Children(func() {
		head := ui.ButtonBase(c).FillWidth().Height(30).PaddingX(10).Gap(10).Radius(theme.RadiusControl).AlignItems(ui.Center)
		if expandable {
			head.Cursor(ui.CursorPointer).OnClick(func() { st.open[key] = !open })
			if head.Hovered() {
				head.Background(t.FlatFace)
			}
		}
		head.Children(func() {
			ui.Icon(c, toolIcon(call.Kind)).Size(14, 14).TextColor(t.Muted)
			ui.Text(c, call.Title).FontSize(theme.Body).TextColor(t.Text).SingleLine().Ellipsis("…").Grow(1)
			if n := len(call.Diffs); n > 1 {
				ui.Text(c, cat.Format(copy.SessionFiles, n)).FontSize(theme.Caption).TextColor(t.Faint)
			} else if n == 1 {
				add, del := diffStat(call.Diffs[0])
				ui.Text(c, "+"+itoa(add)).FontSize(theme.Caption).TextColor(t.Success).FontFeatures("tnum")
				ui.Text(c, "−"+itoa(del)).FontSize(theme.Caption).TextColor(t.Danger).FontFeatures("tnum")
			}
			switch call.Status {
			case domain.ToolPending, domain.ToolInProgress:
				sunbeam.Spinner(c).Size(14, 14)
			case domain.ToolFailed:
				ui.Icon(c, icons.CircleAlert).Size(14, 14).TextColor(t.Danger)
			default:
				ui.Icon(c, icons.Check).Size(14, 14).TextColor(t.Faint)
			}
		})
		if open {
			ui.Column(c).FillWidth().Gap(8).PaddingStart(34).Transition(kit.Enter).Children(func() {
				for i, d := range call.Diffs {
					diff(c.Key(i), t, d)
				}
				if call.Output != "" {
					ui.Column(c).FillWidth().Padding(10, 12).Radius(theme.RadiusControl).Background(t.Subtle).Children(func() {
						ui.Text(c, call.Output).Font(theme.MonoFont).FontSize(theme.Caption + 0.5).TextColor(t.Text).LineHeight(1.5).Selectable().MaxLines(24).Ellipsis("…")
					})
				}
			})
		}
	})
}

func diffStat(d domain.FileDiff) (add, del int) {
	old := lines(d.OldText)
	cur := lines(d.NewText)
	set := map[string]int{}
	for _, l := range old {
		set[l]++
	}
	for _, l := range cur {
		if set[l] > 0 {
			set[l]--
		} else {
			add++
		}
	}
	for _, n := range set {
		del += n
	}
	return
}

func lines(s string) []string {
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// diff shows an edit as removed lines over added lines, the way a review reads.
func diff(c *ui.Context, t theme.Tokens, d domain.FileDiff) {
	kit.Card(c, t).FillWidth().Clip().Children(func() {
		ui.Row(c).Height(30).PaddingX(12).Gap(8).AlignItems(ui.Center).Background(t.Subtle).Children(func() {
			ui.Icon(c, icons.FileDiff).Size(13, 13).TextColor(t.Muted)
			ui.Text(c, d.Path).Font(theme.MonoFont).FontSize(theme.Caption + 0.5).TextColor(t.Text).SingleLine().Ellipsis("…")
		})
		ui.Column(c).FillWidth().PaddingY(6).Children(func() {
			row := func(prefix, text string, bg, fg ui.Color) {
				ui.Row(c).FillWidth().PaddingX(12).Background(bg).Children(func() {
					ui.Text(c, prefix+" "+text).Font(theme.MonoFont).FontSize(theme.Caption + 0.5).TextColor(fg).LineHeight(1.6).PreserveSpaces()
				})
			}
			for _, l := range lines(d.OldText) {
				row("−", l, t.Danger.Alpha(0.08), t.Text)
			}
			for _, l := range lines(d.NewText) {
				row("+", l, t.Success.Alpha(0.09), t.Text)
			}
		})
	})
}

// permission is the agent asking before it acts: a raised panel, because it
// floats above the timeline's flow until it is answered. Its allowing
// option is this page's one yellow action.
func permission(c *ui.Context, t theme.Tokens, store *runtime.Store, cat copy.Catalog, s domain.Session, e domain.Entry, compact bool) {
	req := *e.Permission
	answered := compact || e.Answer != "" || s.Pending == nil || s.Pending.ID != req.ID
	if answered {
		ui.Row(c).Gap(8).AlignItems(ui.Center).PaddingX(10).Transition(kit.Enter).Children(func() {
			ui.Icon(c, icons.Hand).Size(14, 14).TextColor(t.Faint)
			ui.Text(c, req.Title).FontSize(theme.Body).TextColor(t.Muted).SingleLine().Ellipsis("…").Grow(1)
			if e.Answer != "" {
				ui.Text(c, cat.Format(copy.SessionAnswered, e.Answer)).FontSize(theme.Caption).TextColor(t.Faint)
			}
		})
		return
	}
	sunbeam.Panel(c, func() {
		ui.Column(c).Padding(10, 12, 4, 12).Gap(6).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icons.Hand).Size(15, 15).TextColor(t.Warning)
				ui.Text(c, req.Title).FontSize(theme.Heading).FontWeight(500).TextColor(t.Text).Grow(1)
			})
			if req.Detail != "" && req.Detail != req.Title {
				ui.Text(c, req.Detail).Font(theme.MonoFont).FontSize(theme.Caption + 0.5).TextColor(t.Muted).Selectable()
			}
		})
		ui.Row(c).Gap(8).Children(func() {
			first := true
			for _, op := range req.Options {
				op := op
				var b ui.Element
				switch {
				case op.Kind == domain.AllowOnce && first:
					b = sunbeam.PrimaryButton(c.Key(op.ID), op.Name)
					first = false
				case op.Kind == domain.RejectOnce || op.Kind == domain.RejectAlways:
					b = sunbeam.GhostButton(c.Key(op.ID), op.Name)
				default:
					b = sunbeam.Button(c.Key(op.ID), op.Name)
				}
				b.OnClick(func() { _ = store.Orb.Answer(s.ID, req.ID, op.ID) })
			}
		})
	}).FillWidth().Transition(kit.Enter)
}
