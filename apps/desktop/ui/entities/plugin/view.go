package plugin

import (
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/core/domain"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/kit"
	"orb.local/desktop/ui/shared/runtime"
	"orb.local/desktop/ui/shared/theme"
)

// ViewProps wire a drawn Orb View to the window.
type ViewProps struct {
	// Run carries out an action other than opening a page.
	Run func(a domain.ViewAction)
	// Open shows a page of the window.
	Open func(path string)
	// State holds what the user is doing in the view between frames:
	// typed text, a switch flipped before Orb answers, an open dialog.
	State *ViewState
}

// ViewState is a drawn view's own state, kept by whoever draws it.
type ViewState struct {
	text    map[string]*string
	on      map[string]pending
	chosen  map[string]*string
	selects map[string]*kit.SelectState
	confirm map[string]*bool
}

// pending is a switch the user flipped, shown flipped until the tree
// catches up or a few seconds pass.
type pending struct {
	on    bool
	since time.Time
}

func (s *ViewState) init() {
	if s.text == nil {
		s.text, s.on, s.chosen = map[string]*string{}, map[string]pending{}, map[string]*string{}
		s.selects, s.confirm = map[string]*kit.SelectState{}, map[string]*bool{}
	}
}

// View draws an Orb View tree (ADR 031, docs/plugins/ui-contract.md) with
// Orb's own components and tokens: the plugin chose what each thing is and
// its tone; how it looks is the window's.
func View(c *ui.Context, t theme.Tokens, cat copy.Catalog, root domain.ViewNode, p ViewProps) {
	if p.State == nil {
		p.State = &ViewState{}
	}
	p.State.init()
	r := renderer{t: t, cat: cat, p: p}
	r.node(c, root, "0")
}

type renderer struct {
	t   theme.Tokens
	cat copy.Catalog
	p   ViewProps
}

// key names a node for keyed motion and state: its ID, or its path.
func key(n domain.ViewNode, path string) string {
	if n.ID != "" {
		return n.ID
	}
	return path
}

// Tone maps a view tone to a token.
func Tone(t theme.Tokens, tone string) ui.Color {
	switch tone {
	case "muted":
		return t.Muted
	case "faint":
		return t.Faint
	case "accent":
		return t.AccentInk
	case "success":
		return t.Success
	case "danger":
		return t.Danger
	case "warning":
		return t.Warning
	case "info":
		return t.Info
	}
	return t.Text
}

func gap(style string) float32 {
	switch style {
	case "tight":
		return theme.GapTight
	case "group":
		return 16
	}
	return theme.GapRelated
}

// Icon finds an icon of Orb's set by name, with a fallback.
func Icon(name string, fallback *ui.SVG) *ui.SVG {
	if svg, ok := icons.Named(name); ok {
		return svg
	}
	return fallback
}

var unknownOnce sync.Map

func (r renderer) node(c *ui.Context, n domain.ViewNode, path string) {
	t := r.t
	c = c.Key(key(n, path))
	children := func() {
		for i, ch := range n.Children {
			r.node(c, ch, path+"."+strconv.Itoa(i))
		}
	}
	switch n.Type {
	case "stack":
		ui.Column(c).FillWidth().Gap(gap(n.Style)).Children(children)
	case "row":
		// Controls and words line up on their middles; blocks of their
		// own (stats, lists, stacks) on their tops.
		row := ui.Row(c).FillWidth().Gap(gap(n.Style)).Wrap().AlignItems(pick(blocky(n.Children), ui.Start, ui.Center))
		switch n.Align {
		case "center":
			row.Justify(ui.Center)
		case "end":
			row.Justify(ui.End)
		case "between":
			row.Justify(ui.SpaceBetween)
		}
		row.Children(children)
	case "section":
		ui.Column(c).FillWidth().Gap(theme.GapRelated).Children(func() {
			ui.Text(c, n.Title).FontSize(theme.Caption).FontWeight(600).TextColor(t.Muted)
			children()
		})
	case "divider":
		ui.Box(c).FillWidth().Height(1).Background(t.Hairline)
	case "spacer":
		ui.Box(c).Grow(1)
	case "text":
		r.text(c, n)
	case "markdown":
		kit.Markdown(c, t, n.Text, theme.Body, n.Tone == "muted", false)
	case "icon":
		ui.Icon(c, Icon(n.Icon, icons.Puzzle)).Size(16, 16).TextColor(Tone(t, n.Tone))
	case "badge":
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			if n.Tone != "" && n.Tone != "default" {
				kit.Dot(c, Tone(t, n.Tone), 6)
			}
			sunbeam.Badge(c, n.Text)
		})
	case "stat":
		r.stat(c, n)
	case "progress":
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			if n.Label != "" {
				ui.Row(c).FillWidth().Children(func() {
					ui.Text(c, n.Label).FontSize(theme.Body).TextColor(t.Muted).Grow(1).SingleLine().Ellipsis("…")
					ui.Text(c, fmt.Sprintf("%d%%", int(n.Progress*100+0.5))).FontSize(theme.Caption).Font(theme.MonoFont).TextColor(t.Faint)
				})
			}
			sunbeam.Progress(c, n.Progress).FillWidth()
		})
	case "list":
		ui.Column(c).FillWidth().Gap(2).Children(children)
	case "item":
		r.item(c, n)
	case "chart":
		kit.Chart(c, t, r.cat, string(n.Chart))
	case "image":
		if img := kit.DataImage(n.Src, 1<<20); img != nil {
			ui.Image(c, img).MaxWidth(480).Radius(theme.RadiusMD)
		}
	case "time":
		r.time(c, n)
	case "button":
		r.button(c, n, path)
	case "toggle":
		r.toggle(c, n, path)
	case "select":
		r.choose(c, n, path)
	case "field":
		r.field(c, n, path)
	default:
		// An older window meeting a newer component draws nothing for it.
		if _, seen := unknownOnce.LoadOrStore(n.Type, true); !seen {
			slog.Info("orb view: unknown component", "type", n.Type)
		}
	}
}

func (r renderer) text(c *ui.Context, n domain.ViewNode) {
	e := ui.Text(c, n.Text).TextColor(Tone(r.t, n.Tone)).LineHeight(1.45)
	switch n.Style {
	case "title":
		e.Font(theme.DisplayFont).FontSize(theme.Title).FontWeight(500).LineHeight(1.25)
	case "heading":
		e.FontSize(theme.Heading).FontWeight(500).LineHeight(1.35)
	case "caption":
		e.FontSize(theme.Caption)
		if n.Tone == "" {
			e.TextColor(r.t.Muted)
		}
	case "mono":
		e.Font(theme.MonoFont).FontSize(theme.Caption).FontFeatures("tnum")
	default:
		e.FontSize(theme.Body)
	}
	if n.Lines > 0 {
		e.MaxLines(n.Lines).Ellipsis("…")
	}
}

func (r renderer) stat(c *ui.Context, n domain.ViewNode) {
	t := r.t
	ui.Column(c).Gap(2).MinWidth(96).Children(func() {
		ui.Text(c, n.Label).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, n.Value).Font(theme.DisplayFont).FontSize(theme.Title + 2).FontWeight(500).FontFeatures("tnum").
				TextColor(pick(n.Tone == "", t.Text, Tone(t, n.Tone))).SingleLine()
			trend := map[string]*ui.SVG{"up": icons.TrendingUp, "down": icons.TrendingDown, "flat": icons.Minus}[n.Trend]
			if trend != nil {
				ui.Icon(c, trend).Size(14, 14).TextColor(pick(n.Tone == "", t.Faint, Tone(t, n.Tone)))
			}
		})
		if n.Detail != "" {
			ui.Text(c, n.Detail).FontSize(theme.Caption).TextColor(t.Faint).SingleLine().Ellipsis("…")
		}
	})
}

func (r renderer) item(c *ui.Context, n domain.ViewNode) {
	t := r.t
	var row ui.Element
	if n.Action != nil {
		row = ui.ButtonBase(c).Cursor(ui.CursorPointer).Label(n.Title).OnClick(func() { r.act(*n.Action) })
		if row.Hovered() {
			row.Background(t.FlatFace)
		}
	} else {
		row = ui.Row(c)
	}
	row.FillWidth().PaddingX(8).PaddingY(7).Gap(10).Radius(theme.RadiusControl - 2).AlignItems(ui.Center).Children(func() {
		if n.Icon != "" {
			ui.Box(c).Size(26, 26).Radius(8).Center().Background(t.Subtle).Children(func() {
				ui.Icon(c, Icon(n.Icon, icons.CircleDot)).Size(13, 13).TextColor(pick(n.Tone == "", t.Text, Tone(t, n.Tone)))
			})
		}
		ui.Column(c).Grow(1).Shrink(1).Gap(1).Children(func() {
			ui.Text(c, n.Title).FontSize(theme.Body).FontWeight(500).TextColor(t.Text).SingleLine().Ellipsis("…")
			if n.Detail != "" {
				ui.Text(c, n.Detail).FontSize(theme.Caption).TextColor(t.Muted).MaxLines(2).Ellipsis("…")
			}
		})
		if n.Trailing != "" {
			ui.Text(c, n.Trailing).FontSize(theme.Caption).Font(theme.MonoFont).FontFeatures("tnum").TextColor(t.Faint).SingleLine()
		}
		if n.Action != nil && n.Action.Kind == domain.ActOpen {
			ui.Icon(c, icons.ChevronRight).Size(13, 13).TextColor(t.Faint)
		}
	})
}

// time draws a live time and asks for the next frame only when its text
// will change: once a second for a countdown or clock, once a minute for
// a relative time. Between those the view costs nothing.
func (r renderer) time(c *ui.Context, n domain.ViewNode) {
	t, cat := r.t, r.cat
	size := pick[float32](n.Style == "countdown", theme.Display, theme.Body)
	label := r.timeText(time.Now(), n)
	w := float32(len([]rune(label)))*size*0.62 + 4
	ui.Box(c).Height(size * 1.3).Width(w).Label(label).Draw(func(p *ui.Painter, rect ui.Rect) {
		now := p.Now()
		text := r.timeText(now, n)
		font := theme.MonoFont
		if n.Style == "relative" {
			font = theme.TextFont
			p.After(time.Minute - time.Duration(now.Second())*time.Second)
		} else {
			p.After(time.Second - time.Duration(now.Nanosecond()))
		}
		p.RichText(rect.X, rect.Y, 0, ui.Span{Text: text, Size: size, Font: font, Color: pick(n.Tone == "", t.Text, Tone(t, n.Tone))})
	})
	_ = cat
}

func (r renderer) timeText(now time.Time, n domain.ViewNode) string {
	switch n.Style {
	case "clock":
		return n.Until.Local().Format("15:04")
	case "relative":
		if n.Until.After(now) {
			return kit.Until(r.cat, n.Until)
		}
		return kit.Since(r.cat, n.Until)
	}
	d := n.Until.Sub(now)
	if d < 0 {
		d = -d
	}
	d = d.Round(time.Second)
	h, m, s := int(d.Hours()), int(d.Minutes())%60, int(d.Seconds())%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func (r renderer) button(c *ui.Context, n domain.ViewNode, path string) {
	label := n.Text
	var b ui.Element
	switch {
	case label == "" && n.Icon != "":
		b = sunbeam.IconButton(c, Icon(n.Icon, icons.CircleDot), n.Label)
	case n.Style == "primary":
		b = sunbeam.PrimaryButton(c, label)
	case n.Style == "ghost":
		b = sunbeam.GhostButton(c, label)
	default:
		b = sunbeam.Button(c, label)
		if n.Style == "danger" {
			b.TextColor(r.t.Danger)
		}
	}
	if n.Action == nil {
		return
	}
	a := *n.Action
	b.OnClick(func() { r.confirmOr(path, a, func() { r.act(a) }) })
	r.dialog(c, path, a, label)
}

func (r renderer) toggle(c *ui.Context, n domain.ViewNode, path string) {
	t, st := r.t, r.p.State
	on := n.On
	if p, ok := st.on[path]; ok {
		if p.on == n.On || time.Since(p.since) > 4*time.Second {
			delete(st.on, path)
		} else {
			on = p.on
		}
	}
	was := on
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, n.Label).FontSize(theme.Body).TextColor(t.Text).Grow(1)
		sunbeam.Switch(c, &on).Label(n.Label)
	})
	if on != was && n.Action != nil {
		st.on[path] = pending{on: on, since: time.Now()}
		r.act(runtime.WithValue(*n.Action, on))
	}
}

func (r renderer) choose(c *ui.Context, n domain.ViewNode, path string) {
	t, st := r.t, r.p.State
	sel, ok := st.chosen[path]
	if !ok {
		v := n.Value
		sel = &v
		st.chosen[path] = sel
		st.selects[path] = &kit.SelectState{}
	}
	if !st.selects[path].Open && *sel != n.Value {
		*sel = n.Value
	}
	options := make([]kit.Option, len(n.Options))
	for i, o := range n.Options {
		options[i] = kit.Option{Value: o.ID, Label: o.Label}
	}
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		if n.Label != "" {
			ui.Text(c, n.Label).FontSize(theme.Body).TextColor(t.Text).Grow(1)
		}
		if kit.Select(c, t, st.selects[path], sel, options).Changed() && n.Action != nil {
			r.act(runtime.WithValue(*n.Action, *sel))
		}
	})
}

func (r renderer) field(c *ui.Context, n domain.ViewNode, path string) {
	t, st := r.t, r.p.State
	text, ok := st.text[path]
	if !ok {
		v := n.Value
		text = &v
		st.text[path] = text
	}
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		if n.Label != "" {
			ui.Text(c, n.Label).FontSize(theme.Body).TextColor(t.Text)
		}
		hint := n.Placeholder
		if hint == "" {
			hint = n.Label
		}
		in := ui.TextInput(c, text).Placeholder(hint).FillWidth().Height(34).FontSize(theme.Body)
		sunbeam.Field(c, in)
		in.OnSubmit(func() {
			if n.Action != nil {
				r.act(runtime.WithValue(*n.Action, *text))
			}
		})
	})
}

// confirmOr runs fn, or first asks when the action wants confirming.
func (r renderer) confirmOr(path string, a domain.ViewAction, fn func()) {
	if a.Confirm == "" {
		fn()
		return
	}
	open, ok := r.p.State.confirm[path]
	if !ok {
		open = new(bool)
		r.p.State.confirm[path] = open
	}
	*open = true
}

// dialog is the confirmation an action asks for, in Sunbeam's dialog, with
// the control's own words on the button that goes ahead.
func (r renderer) dialog(c *ui.Context, path string, a domain.ViewAction, label string) {
	open, ok := r.p.State.confirm[path]
	if a.Confirm == "" || !ok || !*open {
		return
	}
	sunbeam.Dialog(c.Key("confirm"), open, a.Confirm, func() {
		ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			sunbeam.GhostButton(c, r.cat.Text(copy.PluginCancel)).OnClick(func() { *open = false })
			sunbeam.Button(c, pick(label != "", label, r.cat.Text(copy.PluginsOpen))).OnClick(func() {
				*open = false
				r.act(a)
			})
		})
	})
}

func (r renderer) act(a domain.ViewAction) {
	if a.Kind == domain.ActOpen {
		if r.p.Open != nil {
			r.p.Open(a.Path)
		}
		return
	}
	if r.p.Run != nil {
		r.p.Run(a)
	}
}

// blocky is whether a row holds blocks rather than controls and words.
func blocky(children []domain.ViewNode) bool {
	for _, ch := range children {
		switch ch.Type {
		case "stat", "stack", "list", "section", "chart", "progress":
			return true
		}
	}
	return false
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
