package kit

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"orb.local/core/surface"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/theme"
)

// plot is a ChartSpec read for drawing: category labels and one row of
// values per series.
type plot struct {
	kind   string
	labels []string
	series []surface.ChartSeries
	values [][]float64
	max    float64
}

func readPlot(text string) (plot, bool) {
	var spec surface.ChartSpec
	if err := json.Unmarshal([]byte(text), &spec); err != nil || len(spec.Series) == 0 || len(spec.Data) == 0 {
		return plot{}, false
	}
	p := plot{kind: spec.Type, series: spec.Series, values: make([][]float64, len(spec.Series))}
	for _, row := range spec.Data {
		p.labels = append(p.labels, label(row[spec.X]))
		for i, s := range spec.Series {
			var v float64
			_ = json.Unmarshal(row[s.Key], &v)
			p.values[i] = append(p.values[i], v)
			p.max = math.Max(p.max, v)
		}
	}
	return p, true
}

func label(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

// palette is the series colors: ink first, then the semantic colors.
func palette(t theme.Tokens) []ui.Color {
	return []ui.Color{t.Text, t.Warning, t.Info, t.Success, t.Danger, t.Muted}
}

// chart draws a ChartSpec with its legend; values are in the tooltip.
// Chart draws a ChartSpec (surface.ChartSpec) as goals, posts and plugin
// views show it.
func Chart(c *ui.Context, t theme.Tokens, cat copy.Catalog, text string) {
	p, ok := readPlot(text)
	if !ok {
		return
	}
	colors := palette(t)
	ui.Column(c).FillWidth().Gap(10).Padding(14, 16, 12, 16).Radius(theme.RadiusCard-4).Border(1, t.Hairline).Tooltip(p.summary()).Children(func() {
		height := float32(pick(p.kind == "pie", 150, 170))
		ui.Box(c).FillWidth().Height(height).Draw(func(pt *ui.Painter, r ui.Rect) {
			if p.kind == "pie" {
				p.pie(pt, r, colors, t)
				return
			}
			p.axes(pt, r, t)
		})
		ui.Row(c).Gap(14).Wrap().Children(func() {
			if p.kind == "pie" {
				for i, l := range p.labels {
					legend(c, t, colors[i%len(colors)], l+" "+number(p.values[0][i]))
				}
				return
			}
			for i, s := range p.series {
				legend(c, t, colors[i%len(colors)], pick(s.Label != "", s.Label, s.Key))
			}
		})
	})
}

func legend(c *ui.Context, t theme.Tokens, color ui.Color, text string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(8, 8).Radius(2).Background(color)
		ui.Text(c, text).FontSize(theme.Caption).TextColor(t.Muted).SingleLine()
	})
}

func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func (p plot) summary() string {
	var b strings.Builder
	for i, l := range p.labels {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(l)
		for s := range p.series {
			b.WriteString("  " + number(p.values[s][i]))
		}
	}
	return b.String()
}

// axes draws bar, line, area and scatter charts over three hairline rules,
// with the scale at the left and the categories under the plot.
func (p plot) axes(pt *ui.Painter, r ui.Rect, t theme.Tokens) {
	colors := palette(t)
	const left, bottom, labelSize = 28, 18, 10
	plotR := ui.Rect{X: r.X + left, Y: r.Y + 4, W: r.W - left, H: r.H - bottom - 4}
	top := niceMax(p.max)
	for i := 0; i <= 2; i++ {
		y := plotR.Y + plotR.H*float32(i)/2
		pt.Line(plotR.X, y, plotR.X+plotR.W, y, 1, t.Hairline)
		pt.Text(r.X, y+3, number(top*float64(2-i)/2), labelSize, t.Faint)
	}
	n := len(p.labels)
	slot := plotR.W / float32(n)
	yOf := func(v float64) float32 { return plotR.Y + plotR.H - float32(v/top)*plotR.H }
	for i, l := range p.labels {
		x := plotR.X + slot*float32(i) + slot/2
		w := float32(len([]rune(l))) * labelSize * 0.55
		pt.Text(x-w/2, r.Y+r.H-3, l, labelSize, t.Faint)
	}
	switch p.kind {
	case "bar":
		group := slot * 0.62
		bw := group / float32(len(p.series))
		for s, vals := range p.values {
			for i, v := range vals {
				x := plotR.X + slot*float32(i) + (slot-group)/2 + bw*float32(s)
				y := yOf(v)
				pt.Fill(ui.Rect{X: x + 1, Y: y, W: bw - 2, H: plotR.Y + plotR.H - y}, colors[s%len(colors)], 2)
			}
		}
	default:
		for s, vals := range p.values {
			color := colors[s%len(colors)]
			points := make([][2]float32, len(vals))
			for i, v := range vals {
				points[i] = [2]float32{plotR.X + slot*float32(i) + slot/2, yOf(v)}
			}
			if p.kind == "area" {
				var area ui.Path
				area.MoveTo(points[0][0], plotR.Y+plotR.H)
				for _, q := range points {
					area.LineTo(q[0], q[1])
				}
				area.LineTo(points[len(points)-1][0], plotR.Y+plotR.H).Close()
				pt.FillPath(&area, color.Alpha(0.14))
			}
			if p.kind != "scatter" {
				pt.StrokePolyline(points, 1.75, color)
			}
			for _, q := range points {
				var dot ui.Path
				dot.Circle(q[0], q[1], pick(p.kind == "scatter", float32(3.5), 2.5))
				pt.FillPath(&dot, color)
			}
		}
	}
}

// pie draws the first series as a ring, one wedge per category.
func (p plot) pie(pt *ui.Painter, r ui.Rect, colors []ui.Color, t theme.Tokens) {
	total := 0.0
	for _, v := range p.values[0] {
		total += v
	}
	if total <= 0 {
		return
	}
	cx, cy := r.X+r.H/2, r.Y+r.H/2
	outer, inner := r.H/2-2, r.H/2-26
	start := -math.Pi / 2
	for i, v := range p.values[0] {
		sweep := v / total * 2 * math.Pi
		var wedge ui.Path
		steps := max(2, int(sweep/0.05))
		for k := 0; k <= steps; k++ {
			a := start + sweep*float64(k)/float64(steps)
			x, y := cx+outer*float32(math.Cos(a)), cy+outer*float32(math.Sin(a))
			if k == 0 {
				wedge.MoveTo(x, y)
			} else {
				wedge.LineTo(x, y)
			}
		}
		for k := steps; k >= 0; k-- {
			a := start + sweep*float64(k)/float64(steps)
			wedge.LineTo(cx+inner*float32(math.Cos(a)), cy+inner*float32(math.Sin(a)))
		}
		wedge.Close()
		pt.FillPath(&wedge, colors[i%len(colors)])
		pt.StrokePath(&wedge, 1.5, t.Canvas)
		start += sweep
	}
}

// niceMax rounds a maximum up to 1, 2 or 5 times a power of ten.
func niceMax(v float64) float64 {
	if v <= 0 {
		return 1
	}
	exp := math.Pow(10, math.Floor(math.Log10(v)))
	for _, m := range []float64{1, 2, 2.5, 5, 10} {
		if v <= m*exp {
			return m * exp
		}
	}
	return 10 * exp
}

func pick[T any](cond bool, a, b T) T {
	if cond {
		return a
	}
	return b
}
