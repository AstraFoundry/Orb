// Package ink validates drawing data. It has no keyboard or pointer operations.
package ink

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Coordinates are thousandths of the host-selected canvas, from the top left.
// The tool never addresses a display, a native window or an input target.
type Update struct {
	Square  bool   `json:"square,omitempty"` // center an aspect-preserving grid on the canvas
	Anchor  string `json:"anchor,omitempty"`
	Replace bool   `json:"replace,omitempty"`
	ID      string `json:"id"`
	Seq     int    `json:"seq"`
	Phase   string `json:"phase"`
	Tool    string `json:"tool,omitempty"`
	Color   string `json:"color,omitempty"`
	Width   int    `json:"width,omitempty"`
	Path    string `json:"path,omitempty"`
	Text    string `json:"text,omitempty"`
}
type Point struct {
	X, Y  int
	Move  bool   `json:",omitempty"`
	Color string `json:",omitempty"` // optional color at a stroke start
	Fill  bool   `json:",omitempty"` // fill a closed colored contour
	Glyph string `json:",omitempty"` // a symbol at the first corner of a two-point box
}
type Stroke struct {
	ID, Tool, Color, Text string
	Width                 int
	Points                []Point
	Square                bool
}
type Scene struct {
	Marks   []Stroke
	Preview *Stroke
	paused  bool
	next    int
	last    Update
	retired []string
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,32}$")
var bad = errors.New("invalid drawing update")
var geometry = errors.New("use space-separated x,y integer pairs from 0 to 1000, with at least two points per disconnected stroke")
var sequence = errors.New("unexpected drawing ID or sequence")

// Colors returns the ink vocabulary shared by tool schemas and validation.
func Colors() []string {
	return []string{"blue", "red", "green", "yellow", "orange", "purple", "pink", "brown", "cyan", "teal", "indigo", "magenta", "gray", "mint", "white", "black"}
}

func path(s string) ([]Point, error) {
	if s == "" {
		return nil, nil
	}
	if len(s) > 20480 {
		return nil, geometry
	}
	// A lift separates disconnected strokes within one committed mark.
	// No synthetic connecting line is exposed during incremental preview.
	fields := strings.Fields(strings.ReplaceAll(s, "|", " | "))
	if len(fields) == 0 || len(fields) > 3071 {
		return nil, geometry
	}
	points := make([]Point, 0, min(len(fields), 2048))
	start := 0
	for _, v := range fields {
		if v == "|" {
			if len(points)-start < 2 {
				return nil, geometry
			}
			start = len(points)
			continue
		}
		if len(points) == 2048 {
			return nil, geometry
		}
		// A color belongs only to a stroke's first coordinate. It is part
		// of the immutable point, including the final prefix comparison.
		color, glyph, fill := "", "", false
		if name, point, colored := strings.Cut(v, ":"); colored {
			if base, code, symbol := strings.Cut(name, "@"); symbol {
				value, err := strconv.ParseUint(code, 16, 32)
				r := rune(value)
				if err != nil || len(code) > 6 || !utf8.ValidRune(r) || r == utf8.RuneError || !unicode.IsPrint(r) || !unicode.IsSymbol(r) {
					return nil, geometry
				}
				name, glyph = base, string(r)
			} else {
				name, fill = strings.CutSuffix(name, "!")
			}
			if len(points) != start || !slices.Contains(Colors(), name) {
				return nil, geometry
			}
			color, v = name, point
		}
		x, y, ok := strings.Cut(v, ",")
		a, e1 := strconv.ParseUint(x, 10, 16)
		b, e2 := strconv.ParseUint(y, 10, 16)
		if !ok || e1 != nil || e2 != nil || a > 1000 || b > 1000 {
			return nil, geometry
		}
		points = append(points, Point{X: int(a), Y: int(b), Color: color, Fill: fill, Glyph: glyph, Move: start > 0 && len(points) == start})
	}
	if start > 0 && len(points)-start < 2 {
		return nil, geometry
	}
	return points, nil
}

// Check the cumulative stroke, including any boundary crossed by a delta.
// A symbol is atomic and cannot turn into a line in a later packet.
func countGlyphs(points []Point) (int, bool) {
	n := 0
	for i, p := range points {
		if p.Glyph == "" {
			continue
		}
		if i != 0 && !p.Move || i+1 >= len(points) || points[i+1].Move || i+2 < len(points) && !points[i+2].Move ||
			points[i+1].X <= p.X || points[i+1].Y <= p.Y {
			return 0, false
		}
		n++
	}
	return n, true
}

func style(u Update, points []Point) (Stroke, error) {
	if len(points) == 0 || u.Width < 0 || u.Width > 16 {
		return Stroke{}, errors.New("supply a path and use a width between 1 and 16")
	}
	switch u.Tool {
	case "pen", "marker":
		if u.Text != "" {
			return Stroke{}, errors.New("omit text for a pen or marker")
		}
	case "text":
		if len(points) != 1 || strings.TrimSpace(u.Text) == "" || utf8.RuneCountInString(u.Text) > 120 || strings.ContainsFunc(u.Text, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return Stroke{}, errors.New("text takes one point and one printable line of at most 120 characters")
		}
	default:
		return Stroke{}, errors.New("use pen, marker or text as the tool")
	}
	if u.Color == "" {
		u.Color = "blue"
	}
	if !slices.Contains(Colors(), u.Color) || u.Tool == "text" && points[0].Color != "" {
		return Stroke{}, errors.New("invalid ink color")
	}
	if u.Width == 0 {
		u.Width = 3
		if u.Tool == "marker" {
			u.Width = 12
		}
	}
	return Stroke{u.ID, u.Tool, u.Color, u.Text, u.Width, points, u.Square}, nil
}

// Confirmed discards unfinished work at a picture boundary.
func (s Scene) Confirmed() Scene { return Scene{Marks: s.Marks} }

// Apply is transactional. Points on delta and resume are absolute suffixes.
// A final path is cumulative and may only extend the preview. A repeated
// delivery of the last packet returns the same scene without repainting.
func (s Scene) Apply(u Update) (Scene, bool, error) {
	index := -1
	if u.Replace {
		index = len(s.Marks) - 1
	}
	return s.apply(u, index)
}

// Revise preserves layer order. Only a host with a validated target may
// supply this index. The wire format cannot select a layer.
func (s Scene) Revise(u Update, index int) (Scene, bool, error) {
	if index < 0 || index >= len(s.Marks) || u.Phase == "erase" || u.Replace != (u.Phase == "ready") {
		return s, false, bad
	}
	return s.apply(u, index)
}

func (s Scene) apply(u Update, index int) (Scene, bool, error) {
	if !identifier.MatchString(u.ID) || u.Seq < 0 || u.Seq > 4096 {
		return s, false, bad
	}
	// Only the host can resolve a text anchor from the current picture.
	if u.Anchor != "" || (u.Replace && u.Phase != "ready") {
		return s, false, bad
	}
	if u == s.last {
		return s, false, nil
	}
	// A streamed suffix can start at a pen lift. Validate both strokes
	// at the boundary and preserve the Move flag for the final prefix check.
	raw, lift := strings.CutPrefix(u.Path, "|")
	if lift && (u.Phase != "delta" || s.Preview == nil || len(u.Path) > 20480) {
		return s, false, geometry
	}
	points, err := path(raw)
	if err != nil {
		return s, false, err
	}
	if lift {
		prior := s.Preview.Points
		if len(prior) < 2 || prior[len(prior)-1].Move || len(points) < 2 || points[1].Move {
			return s, false, geometry
		}
		points[0].Move = true
	}
	next := s
	next.last = u
	bare := !u.Square && u.Tool == "" && u.Color == "" && u.Width == 0 && u.Text == ""
	if s.Preview == nil {
		if u.Seq != 0 || slices.Contains(s.retired, u.ID) {
			return s, false, sequence
		}
		i := slices.IndexFunc(s.Marks, func(m Stroke) bool { return m.ID == u.ID })
		if u.Phase == "erase" {
			if i < 0 || !bare || len(points) != 0 || len(s.retired) >= 64 {
				return s, false, bad
			}
			next.Marks = slices.Delete(slices.Clone(s.Marks), i, i+1)
			next.retired = append(slices.Clone(s.retired), u.ID)
			return next, true, nil
		}
		if i >= 0 && (!u.Replace || i != index) || len(s.Marks) >= 32 && index < 0 || (u.Phase != "begin" && u.Phase != "ready") {
			return s, false, sequence
		}
		m, err := style(u, points)
		if err != nil {
			return s, false, err
		}
		next.Preview = &m
	} else {
		if u.Seq != s.next || u.ID != s.Preview.ID || !bare {
			return s, false, sequence
		}
		m := *s.Preview
		switch u.Phase {
		case "delta", "resume":
			if (u.Phase == "resume") != s.paused || m.Tool == "text" || len(points) == 0 || len(m.Points)+len(points) > 2048 {
				return s, false, bad
			}
			if !lift && points[0].Color != "" {
				return s, false, geometry
			}
			m.Points = slices.Concat(m.Points, points)
			next.paused = false
		case "pause":
			if s.paused || len(points) != 0 {
				return s, false, bad
			}
			next.paused = true
		case "cancel":
			if len(points) != 0 || len(s.retired) >= 64 {
				return s, false, bad
			}
			next.retired = append(slices.Clone(s.retired), u.ID)
			next.Preview = nil
			next.paused = false
			return next, true, nil
		case "ready":
			if s.paused {
				return s, false, bad
			}
			if len(points) != 0 {
				if len(points) < len(m.Points) || !slices.Equal(points[:len(m.Points)], m.Points) || m.Tool == "text" && len(points) != 1 {
					return s, false, bad
				}
				m.Points = points
			}
		default:
			return s, false, bad
		}
		next.Preview = &m
	}
	// DisplayBoard hides the selected layer during revision playback
	// (ADR 042). Keep its geometry for rollback, but count the visible
	// replacement only. Check before deletion so indices stay stable.
	total := len(next.Preview.Points)
	symbols, ok := countGlyphs(next.Preview.Points)
	if !ok {
		return s, false, geometry
	}
	for i, m := range next.Marks {
		if i != index {
			total += len(m.Points)
			n, valid := countGlyphs(m.Points)
			if !valid {
				return s, false, geometry
			}
			symbols += n
		}
	}
	if total > 8192 || symbols > 128 {
		return s, false, bad
	}
	// Corrections retire exactly one mark on commit. A cancelled
	// preview or an invalid replacement leaves the old drawing intact.
	if u.Replace && len(next.Marks) > 0 {
		if displaced := next.Marks[index].ID; displaced != "" && displaced != u.ID {
			if len(next.retired) >= 64 {
				return s, false, bad
			}
			next.retired = append(slices.Clone(next.retired), displaced)
		}
		next.Marks = slices.Delete(slices.Clone(next.Marks), index, index+1)
	}
	next.next = u.Seq + 1
	if u.Phase == "ready" {
		// A fill is only meaningful on a closed subpath. Never let the
		// compositor join an incomplete contour on commit.
		pts := next.Preview.Points
		for start, i := 0, 1; i <= len(pts); i++ {
			if i < len(pts) && !pts[i].Move {
				continue
			}
			first, last := pts[start], pts[i-1]
			if first.Fill && (i-start < 4 || first.X != last.X || first.Y != last.Y) {
				return s, false, geometry
			}
			start = i
		}
		if index >= 0 {
			next.Marks = slices.Insert(next.Marks, index, *next.Preview)
		} else {
			next.Marks = append(slices.Clone(next.Marks), *next.Preview)
		}
		next.Preview = nil
	}
	return next, true, nil
}

// ResolveAnchor maps a one-shot local path into a host-verified caption
// rectangle, expressed in thousandths of the shared window.
func (u Update) ResolveAnchor(lo, hi Point) (Update, error) {
	if u.Square || u.Anchor == "" || u.Phase != "ready" || u.Seq != 0 || lo.X < 0 || lo.Y < 0 || hi.X > 1000 || hi.Y > 1000 || hi.X <= lo.X || hi.Y <= lo.Y {
		return Update{}, bad
	}
	pts, err := path(u.Path)
	if err != nil || len(pts) == 0 {
		return Update{}, bad
	}
	var out strings.Builder
	for i, p := range pts {
		if p.Glyph != "" {
			return Update{}, bad
		}
		if i > 0 {
			out.WriteByte(' ')
		}
		if p.Move {
			out.WriteString("| ")
		}
		if p.Color != "" {
			out.WriteString(p.Color)
			if p.Fill {
				out.WriteByte('!')
			}
			out.WriteByte(':')
		}
		out.WriteString(strconv.Itoa(lo.X + (p.X*(hi.X-lo.X)+500)/1000))
		out.WriteByte(',')
		out.WriteString(strconv.Itoa(lo.Y + (p.Y*(hi.Y-lo.Y)+500)/1000))
	}
	u.Anchor = ""
	u.Path = out.String()
	return u, nil
}
