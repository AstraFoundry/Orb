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

// Coordinates are thousandths of the shared window, from the top left.
// The tool never addresses a display, a native window or an input target.
type Update struct {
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
	X, Y int
	Move bool `json:",omitempty"`
}
type Stroke struct {
	ID, Tool, Color, Text string
	Width                 int
	Points                []Point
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
		x, y, ok := strings.Cut(v, ",")
		a, e1 := strconv.ParseUint(x, 10, 16)
		b, e2 := strconv.ParseUint(y, 10, 16)
		if !ok || e1 != nil || e2 != nil || a > 1000 || b > 1000 {
			return nil, geometry
		}
		points = append(points, Point{X: int(a), Y: int(b), Move: start > 0 && len(points) == start})
	}
	if start > 0 && len(points)-start < 2 {
		return nil, geometry
	}
	return points, nil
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
	switch u.Color {
	case "":
		u.Color = "blue"
	case "blue", "red", "green", "yellow", "white", "black":
	default:
		return Stroke{}, errors.New("choose blue, red, green, yellow, white or black for color")
	}
	if u.Width == 0 {
		u.Width = 3
		if u.Tool == "marker" {
			u.Width = 12
		}
	}
	return Stroke{u.ID, u.Tool, u.Color, u.Text, u.Width, points}, nil
}

// Confirmed discards unfinished work at a picture boundary.
func (s Scene) Confirmed() Scene { return Scene{Marks: s.Marks} }

// Apply is transactional. Points on delta and resume are absolute suffixes.
// A final path is cumulative and may only extend the preview. A repeated
// delivery of the last packet returns the same scene without repainting.
func (s Scene) Apply(u Update) (Scene, bool, error) {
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
	points, err := path(u.Path)
	if err != nil {
		return s, false, err
	}
	next := s
	next.last = u
	bare := u.Tool == "" && u.Color == "" && u.Width == 0 && u.Text == ""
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
		if i >= 0 && (!u.Replace || i != len(s.Marks)-1) || len(s.Marks) >= 32 && !u.Replace || (u.Phase != "begin" && u.Phase != "ready") {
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
	// Corrections retire exactly one mark on commit. A cancelled
	// preview or an invalid replacement leaves the old drawing intact.
	if u.Replace && len(next.Marks) > 0 {
		last := len(next.Marks) - 1
		if displaced := next.Marks[last].ID; displaced != u.ID {
			if len(next.retired) >= 64 {
				return s, false, bad
			}
			next.retired = append(slices.Clone(next.retired), displaced)
		}
		next.Marks = next.Marks[:last]
	}
	total := len(next.Preview.Points)
	for _, m := range next.Marks {
		total += len(m.Points)
	}
	if total > 8192 {
		return s, false, bad
	}
	next.next = u.Seq + 1
	if u.Phase == "ready" {
		next.Marks = append(slices.Clone(next.Marks), *next.Preview)
		next.Preview = nil
	}
	return next, true, nil
}

// ResolveAnchor maps a one-shot local path into a host-verified caption
// rectangle, expressed in thousandths of the shared window.
func (u Update) ResolveAnchor(lo, hi Point) (Update, error) {
	if u.Anchor == "" || u.Phase != "ready" || u.Seq != 0 || lo.X < 0 || lo.Y < 0 || hi.X > 1000 || hi.Y > 1000 || hi.X <= lo.X || hi.Y <= lo.Y {
		return Update{}, bad
	}
	pts, err := path(u.Path)
	if err != nil || len(pts) == 0 {
		return Update{}, bad
	}
	var out strings.Builder
	for i, p := range pts {
		if i > 0 {
			out.WriteByte(' ')
		}
		if p.Move {
			out.WriteString("| ")
		}
		out.WriteString(strconv.Itoa(lo.X + (p.X*(hi.X-lo.X)+500)/1000))
		out.WriteByte(',')
		out.WriteString(strconv.Itoa(lo.Y + (p.Y*(hi.Y-lo.Y)+500)/1000))
	}
	u.Anchor = ""
	u.Path = out.String()
	return u, nil
}
