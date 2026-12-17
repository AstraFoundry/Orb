package computer

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"math"
	"slices"
	"strings"

	"orb.local/core/ink"
)

// DisplaySurface is local window-server geometry, ordered front to back.
// It never becomes a control ID, preview, or model-visible window list.
type DisplaySurface struct {
	ID         uint32
	Title      string
	Names      []string
	Own        bool
	X, Y, W, H int
}

func (s DisplaySurface) rect() image.Rectangle { return image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H) }
func (d Display) bounds() image.Rectangle      { return image.Rect(d.X, d.Y, d.X+d.W, d.Y+d.H) }

// Retina captures can be larger than the logical display.
func (d Display) captureSize(data []byte) image.Point {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || math.Abs(float64(cfg.Width)*float64(d.H)/float64(cfg.Height)/float64(d.W)-1) > .01 {
		return image.Point{}
	}
	return image.Pt(cfg.Width, cfg.Height)
}

// The literal finder uses the on-device caption reader and returns only a
// match. DisplayBoard.Snapshot is the separate, explicit visual read.
type DisplayLocator struct {
	Surfaces func(context.Context, bool) ([]DisplaySurface, error)
	Capture  func(context.Context) ([]byte, error)
}

// Compare the window identity as well as bounds across both samples.
type displayMatch struct {
	image.Rectangle
	window uint32
}

func (l DisplayLocator) find(ctx context.Context, d Display, label string, window bool) (displayMatch, string) {
	var none displayMatch
	if l.Surfaces == nil || ctx.Err() != nil {
		return none, "display_unavailable"
	}
	surfaces, err := l.Surfaces(ctx, window)
	if err != nil {
		return none, "display_unavailable"
	}
	if window {
		var hit displayMatch
		for i, s := range surfaces {
			if s.Own || s.ID == 0 || !strings.EqualFold(s.Title, label) && !slices.ContainsFunc(s.Names, func(n string) bool { return strings.EqualFold(n, label) }) {
				continue
			}
			box := s.rect()
			if box.Empty() || !box.In(d.bounds()) {
				continue
			}
			// Never outline a covered window as if its contents were visible.
			if slices.ContainsFunc(surfaces[:i], func(front DisplaySurface) bool { return front.rect().Overlaps(box) }) {
				continue
			}
			if !hit.Empty() {
				return none, "display_ambiguous"
			}
			hit = displayMatch{box, s.ID}
		}
		if hit.Empty() {
			return none, "display_missing"
		}
		return hit, ""
	}
	if l.Capture == nil {
		return none, "display_unavailable"
	}
	data, err := l.Capture(ctx)
	if err != nil || ctx.Err() != nil {
		return none, "display_unavailable"
	}
	size := d.captureSize(data)
	if size == (image.Point{}) {
		return none, "display_unavailable"
	}
	words := readCellWords(ctx, data, size)
	if words == nil || ctx.Err() != nil {
		return none, "display_unavailable"
	}
	box, status := displayCaption(d, size, words, label, surfaces)
	return displayMatch{Rectangle: box}, status
}

// Allow OCR to split a mixed-language label at spaces, but never bridge
// lines, distant controls, low-confidence text or a second occurrence.
// Do not equate homophones or similar-looking letters and numbers.
func displayCaption(d Display, size image.Point, words []cellWord, label string, surfaces []DisplaySurface) (image.Rectangle, string) {
	w := Window{X: d.X, Y: d.Y, W: d.W, H: d.H}
	want := strings.ToLower(strings.Join(strings.Fields(label), ""))
	var hit, none image.Rectangle
	for i := range words {
		var last, box image.Rectangle
		var found string
		strong := true
		for _, word := range words[i:min(i+6, len(words))] {
			found += strings.ToLower(word.Text)
			if !strings.HasPrefix(want, found) {
				break
			}
			r := word.bounds(w, size)
			if r.Dx() < 2 || r.Dy() < 4 {
				break
			}
			if !last.Empty() {
				overlap := min(last.Max.Y, r.Max.Y) - max(last.Min.Y, r.Min.Y)
				gap := r.Min.X - last.Max.X
				if overlap*2 < max(last.Dy(), r.Dy()) || gap < -1 || gap > max(last.Dy(), r.Dy()) {
					break
				}
			}
			last, box = r, box.Union(r)
			// Vision returned 0.5 on correctly transcribed mixed-script
			// labels in the Mac fixture. This passive ring requires two
			// full literal matches at identical bounds. Window captions
			// and any target usable for input retain their stricter limits.
			strong = strong && word.Confidence >= .5 && word.Confidence <= 1
			if found != want {
				continue
			}
			// An echoed transcript inside Orb cannot ground its own request.
			if slices.ContainsFunc(surfaces, func(s DisplaySurface) bool { return s.Own && s.rect().Overlaps(box) }) {
				break
			}
			if !hit.Empty() {
				return none, "display_ambiguous"
			}
			if !strong {
				return none, "display_missing"
			}
			hit = box
			break
		}
	}
	if hit.Empty() {
		return none, "display_missing"
	}
	return hit, ""
}

// Fit a rounded outline to the verified host rectangle. A transient ring
// has no ID and never changes the user's committed freehand strokes.
func displayRing(base ink.Scene, d Display, r image.Rectangle) ink.Scene {
	box := r.Inset(-8).Intersect(d.bounds().Inset(3))
	radius := min(22, box.Dx()/2, box.Dy()/2)
	stroke := ink.Stroke{Tool: "pen", Color: "red", Width: 4}
	for i, c := range []image.Point{
		{X: box.Max.X - radius, Y: box.Min.Y + radius}, {X: box.Max.X - radius, Y: box.Max.Y - radius},
		{X: box.Min.X + radius, Y: box.Max.Y - radius}, {X: box.Min.X + radius, Y: box.Min.Y + radius},
	} {
		for j := 0; j <= 8; j++ {
			a := float64((i-1)*8+j) * math.Pi / 16
			x := float64(c.X-d.X) + math.Cos(a)*float64(radius)
			y := float64(c.Y-d.Y) + math.Sin(a)*float64(radius)
			stroke.Points = append(stroke.Points, ink.Point{X: int(math.Round(1000 * x / float64(d.W))), Y: int(math.Round(1000 * y / float64(d.H)))})
		}
	}
	stroke.Points = append(stroke.Points, stroke.Points[0])
	base.Marks = append(slices.Clone(base.Marks), stroke)
	return base
}
