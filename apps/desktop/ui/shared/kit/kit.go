// Package kit holds Orb's small UI primitives on top of Sunbeam: page
// headings, empty notes, status marks, chips, ghost icon buttons, relative
// times and the shared enter motion. Pages and widgets compose these; they
// never pick colors themselves.
package kit

import (
	"strings"
	"time"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/icons"
	"orb.local/desktop/ui/shared/theme"
)

// Enter is the shared arrival of an element: it rises 8 DIPs and fades in
// on Sunbeam's spring. Exit collapses it and fades it out, faster.
var Enter = ui.ElementTransition{
	Animation:    &theme.Appear,
	Enter:        &ui.Motion{Y: 8, Opacity: 0, Scale: 0.98},
	Exit:         &ui.Motion{Opacity: 0, Collapse: true, Scale: 0.98},
	ExitDuration: 180 * time.Millisecond,
}

// PageTitle is a page's one display line, in Fraunces, with an optional
// lead under it that adds what the title cannot say.
func PageTitle(c *ui.Context, t theme.Tokens, title, lead string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).Font(theme.DisplayFont).FontSize(theme.Display).FontWeight(400).TextColor(t.Text).LetterSpacing(-0.02)
		if lead != "" {
			Hint(c, t, lead).Margin(4, 0, 0, 0)
		}
	})
}

// SectionTitle names a group of rows.
func SectionTitle(c *ui.Context, t theme.Tokens, text string) ui.Element {
	return ui.Text(c, text).FontSize(theme.Caption + 0.5).FontWeight(500).TextColor(t.Muted).SingleLine()
}

// EmptyNote fills a body that has nothing to show yet: what is missing, then
// the next step.
func EmptyNote(c *ui.Context, t theme.Tokens, state, next string) ui.Element {
	return ui.Column(c).Gap(4).Padding(20, 16).Children(func() {
		ui.Text(c, state).FontSize(theme.Body).FontWeight(500).TextColor(t.Text)
		if next != "" {
			ui.Text(c, next).FontSize(theme.Body).TextColor(t.Muted).LineHeight(1.5)
		}
	})
}

// Card is a flat card on the canvas: card fill, hairline, no shadow.
func Card(c *ui.Context, t theme.Tokens) ui.Element {
	return ui.Column(c).Background(t.Card).Border(1, t.Border).Radius(theme.RadiusCard)
}

// Dot is a small round mark in a semantic color.
func Dot(c *ui.Context, color ui.Color, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Radius(size / 2).Background(color)
}

// Ghost is a 28-DIP square icon button with no face until hovered, named in
// its tooltip.
func Ghost(c *ui.Context, t theme.Tokens, icon *ui.SVG, label string) ui.Element {
	e := ui.ButtonBase(c).Size(28, 28).Radius(theme.RadiusControl - 2).Center().Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	switch {
	case e.Pressed():
		e.Background(t.FlatHover).Scale(0.96, 0.96)
	case e.Hovered():
		e.Background(t.FlatFace)
	}
	color := t.Muted
	if e.Hovered() {
		color = t.Text
	}
	return e.TextColor(color).Children(func() { ui.Icon(c, icon).Size(16, 16) })
}

// Chip is a quiet pill: an icon and a short label. Clickable when onClick is set.
func Chip(c *ui.Context, t theme.Tokens, icon *ui.SVG, label string, onClick func()) ui.Element {
	var e ui.Element
	if onClick != nil {
		e = ui.ButtonBase(c).Cursor(ui.CursorPointer).OnClick(onClick)
	} else {
		e = ui.Row(c)
	}
	e.Height(26).PaddingX(10).Gap(6).Radius(13).AlignItems(ui.Center).Background(t.FlatFace)
	if onClick != nil && e.Hovered() {
		e.Background(t.FlatHover)
	}
	return e.Children(func() {
		if icon != nil {
			ui.Icon(c, icon).Size(13, 13).TextColor(t.Muted)
		}
		ui.Text(c, label).FontSize(theme.Caption + 0.5).TextColor(t.Text).SingleLine().Ellipsis("…").MaxWidth(180)
	})
}

// Since writes how long ago t was, briefly: "now", "4m", "2h", "3d".
func Since(cat copy.Catalog, t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return cat.Text(copy.TimeNow)
	case d < time.Hour:
		return cat.Format(copy.TimeMinutes, int(d.Minutes()))
	case d < 24*time.Hour:
		return cat.Format(copy.TimeHours, int(d.Hours()))
	default:
		return cat.Format(copy.TimeDays, int(d.Hours()/24))
	}
}

// Until writes when t comes: a clock time today, or weekday and time.
func Until(cat copy.Catalog, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	if cat.Zh() {
		return [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[t.Weekday()] + " " + t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}

// Segmented is Sunbeam's segmented control, re-exported so pages import kit only.
func Segmented(c *ui.Context, selected *int, labels ...string) ui.Element {
	return sunbeam.Segmented(c, selected, labels...)
}

// Page frames a list page: a draggable top under the title bar, the title
// and lead, and a scrolling body centered at a readable width.
func Page(c *ui.Context, t theme.Tokens, title, lead string, trailing func(), body func()) {
	bar := c.TitleBar()
	top := max(bar.Height, theme.TitleBar)
	ui.Column(c).Fill().Children(func() {
		ui.Box(c).Height(top).FillWidth().DragWindow()
		ui.Scroll(c).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(12, theme.Gutter, 48, theme.Gutter).Children(func() {
				ui.Column(c).FillWidth().MaxWidth(760).Gap(theme.GapGroup).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.End).Gap(12).Children(func() {
						ui.Column(c).Grow(1).Children(func() { PageTitle(c, t, title, lead) })
						if trailing != nil {
							trailing()
						}
					})
					body()
				})
			})
		})
	})
}

// Rows is a card of rows separated by hairlines.
func Rows(c *ui.Context, t theme.Tokens, build func()) ui.Element {
	return Card(c, t).Clip().Dividers(1, t.Hairline).Children(build)
}

// Row is one row of a card: 12 × 16 DIP insets, at least 56 DIPs tall.
func Row(c *ui.Context) ui.Element {
	return ui.Row(c).FillWidth().MinHeight(56).Padding(12, 16).Gap(12).AlignItems(ui.Center)
}

// Group is a section title over its card.
func Group(c *ui.Context, t theme.Tokens, title string, build func()) ui.Element {
	return ui.Column(c).FillWidth().Gap(theme.GapRelated).Children(func() {
		if title != "" {
			SectionTitle(c, t, title).PaddingX(4)
		}
		build()
	})
}

// Plain turns short Markdown into one plain line for places that show text
// as a single line: code and emphasis marks go, links keep their label,
// whitespace collapses.
func Plain(s string) string {
	r := strings.NewReplacer("`", "", "**", "", "__", "", "*", "", "# ", "")
	s = r.Replace(s)
	for {
		i := strings.Index(s, "](")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], ")")
		k := strings.LastIndex(s[:i], "[")
		if j < 0 || k < 0 {
			break
		}
		s = s[:k] + s[k+1:i] + s[i+j+1:]
	}
	return strings.Join(strings.Fields(s), " ")
}

// Hint is a small info glyph carrying a description in its tooltip, set
// after a label: the description is there when wanted and out of the way
// otherwise.
func Hint(c *ui.Context, t theme.Tokens, text string) ui.Element {
	e := ui.Box(c).Size(18, 18).Center().Focusable().Tooltip(text).Description(text).Cursor(ui.CursorDefault)
	color := t.Faint
	if e.Hovered() || e.Focused() {
		color = t.Muted
	}
	return e.Children(func() { ui.Icon(c, icons.Info).Size(13, 13).TextColor(color) })
}

// Label is a row's label, with its description as a Hint when it has one.
func Label(c *ui.Context, t theme.Tokens, text, hint string) ui.Element {
	return ui.Row(c).Grow(1).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, text).FontSize(theme.Body + 1).TextColor(t.Text)
		if hint != "" {
			Hint(c, t, hint)
		}
	})
}
