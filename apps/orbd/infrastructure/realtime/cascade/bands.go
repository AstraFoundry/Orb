package cascade

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"orb.local/core/ink"
)

// Sutherland-Hodgman clipping against two parallel half-planes. Work on
// the same flattened polygon as the display. Reject disconnected cuts
// rather than joining disjoint components across the clipping edge.
func clipBand(poly []contourPoint, limit float64, lower bool) []contourPoint {
	if len(poly) == 0 {
		return nil
	}
	var out []contourPoint
	previous := poly[len(poly)-1]
	cuts := 0
	for _, point := range poly {
		if (previous.x < limit) != (point.x < limit) {
			cuts++
			if cuts > 2 {
				return nil
			}
			out = append(out, previous.mix(point, (limit-previous.x)/(point.x-previous.x)))
		}
		if (point.x >= limit) == lower {
			out = append(out, point)
		}
		previous = point
	}
	return out
}

// The caller supplies one closed silhouette and an ordered palette.
// Each boundary is computed from the same source, including in previews.
func stripeContour(path string, palette []string, horizontal bool) (string, bool) {
	if len(palette) < 2 || len(palette) > 8 {
		return "", false
	}
	scene, _, err := (ink.Scene{}).Apply(ink.Update{ID: "shape", Phase: "ready", Tool: "pen", Path: path})
	if err != nil {
		return "", false
	}
	points := scene.Marks[0].Points
	var polygon []contourPoint
	lo, hi := 1000.0, 0.0
	for _, v := range points[:len(points)-1] {
		p := vertex(v)
		if horizontal {
			p.x, p.y = p.y, p.x
		}
		polygon = append(polygon, p)
		lo, hi = min(lo, p.x), max(hi, p.x)
	}
	step := (hi - lo) / float64(len(palette))
	if step < 2 {
		return "", false
	}
	var bands []string
	for i, color := range palette {
		if !slices.Contains(ink.Colors(), color) {
			return "", false
		}
		part := polygon
		if i > 0 {
			part = clipBand(part, lo+float64(i)*step, true)
		}
		if i+1 < len(palette) {
			part = clipBand(part, lo+float64(i+1)*step, false)
		}
		var vertices []string
		for _, p := range part {
			if horizontal {
				p.x, p.y = p.y, p.x
			}
			v := fmt.Sprintf("%d,%d", int(math.Round(p.x)), int(math.Round(p.y)))
			if len(vertices) == 0 || vertices[len(vertices)-1] != v {
				vertices = append(vertices, v)
			}
		}
		if len(vertices) < 3 {
			return "", false
		}
		if vertices[len(vertices)-1] != vertices[0] {
			vertices = append(vertices, vertices[0])
		}
		if len(vertices) < 4 {
			return "", false
		}
		bands = append(bands, color+"!:"+strings.Join(vertices, " "))
	}
	return strings.Join(bands, " | "), true
}
