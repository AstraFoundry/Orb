package cascade

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"orb.local/core/ink"
)

// Attach only when the design explicitly calls for connected parts.
// Following Yin et al.'s distinction between intended junctions and loose
// ends, consider a narrow support's direction and span, not proximity alone.
// Append the join so a streamed preview stays an exact prefix (ADR 042).
func attachSupports(style ink.Update, path, raw string) (string, string) {
	style.Path = path
	scene, _, err := (ink.Scene{}).Apply(style)
	if err != nil || len(scene.Marks) != 1 {
		return path, raw
	}
	var batch contourBatch
	if json.Unmarshal([]byte(raw), &batch) != nil || len(batch.Strokes) >= maxContours {
		return path, raw
	}
	var shapes [][]ink.Point
	pts := scene.Marks[0].Points
	start := 0
	for i := 1; i <= len(pts); i++ {
		if i == len(pts) || pts[i].Move {
			shapes = append(shapes, pts[start:i])
			start = i
		}
	}
	// A narrow decorative band is not a structural support. Keep bands
	// as possible targets but never grow lines out of their edges.
	var patterned []bool
	for _, record := range batch.Strokes {
		var spec struct {
			Path  string
			Kind  string
			Bands []string
		}
		if json.Unmarshal(record, &spec) != nil {
			return path, raw
		}
		count := strings.Count(spec.Path, "M")
		if spec.Kind != "" {
			count = 1
		}
		for range max(len(spec.Bands), count) {
			patterned = append(patterned, len(spec.Bands) > 0)
		}
	}
	if len(patterned) != len(shapes) {
		return path, raw
	}
	var extra []string
	for index, shape := range shapes {
		if patterned[index] {
			continue
		}
		for _, end := range supportEnds(shape) {
			distance := end.gap(shapes, index)
			if distance < 1 || distance > math.Min(96, end.length/2) {
				continue
			}
			// A broad post is only extended across a shallow gap to
			// a matching surface spanning the entire width of its end.
			if end.length < 8*end.half.norm() || end.half.norm() > 30 {
				left, right := end, end
				left.center = end.center.minus(end.half)
				right.center = end.center.minus(contourPoint{-end.half.x, -end.half.y})
				if distance > end.half.norm() || math.Abs(left.gap(shapes, index)-distance) > 1 || math.Abs(right.gap(shapes, index)-distance) > 1 {
					continue
				}
			}
			record := end.extension(distance, shape[0].Color)
			line, ok := contourPath(record)
			if !ok {
				continue
			}
			extra = append(extra, line)
			batch.Strokes = append(batch.Strokes, record)
			if len(batch.Strokes) > maxContours {
				return path, raw
			}
		}
	}
	if len(extra) == 0 {
		return path, raw
	}
	style.Path = path + " | " + strings.Join(extra, " | ")
	updated, _ := json.Marshal(batch)
	if _, _, err := (ink.Scene{}).Apply(style); err != nil || len(updated) > 40<<10 {
		return path, raw
	}
	return style.Path, string(updated)
}

type supportEnd struct {
	center, dir, half contourPoint
	length            float64
}

func vertex(p ink.Point) contourPoint                    { return contourPoint{float64(p.X), float64(p.Y)} }
func (p contourPoint) minus(q contourPoint) contourPoint { return contourPoint{p.x - q.x, p.y - q.y} }
func (p contourPoint) cross(q contourPoint) float64      { return p.x*q.y - p.y*q.x }
func (p contourPoint) norm() float64                     { return math.Hypot(p.x, p.y) }

// Identify a flat end by its two long, roughly parallel flanks.
// The other end can be rounded or slightly tapered. Coordinates are
// thousandths of a square. Limits keep joins local to narrow supports.
func supportEnds(shape []ink.Point) []supportEnd {
	if !shape[0].Fill {
		if len(shape) != 2 {
			return nil
		}
		a, b := vertex(shape[0]), vertex(shape[1])
		length := b.minus(a).norm()
		if length < 80 {
			return nil
		}
		dir := contourPoint{(b.x - a.x) / length, (b.y - a.y) / length}
		return []supportEnd{{center: b, dir: dir, length: length}, {center: a, dir: contourPoint{-dir.x, -dir.y}, length: length}}
	}
	n := len(shape) - 1
	var ends []supportEnd
	for i := 0; i < n; i++ {
		a, b := vertex(shape[i]), vertex(shape[(i+1)%n])
		mid := a.mix(b, .5)
		half := mid.minus(a)
		if half.norm() < 1 || half.norm() > 60 {
			continue
		}
		c, d := vertex(shape[(i+n-1)%n]), vertex(shape[(i+2)%n])
		axis := mid.minus(c.mix(d, .5))
		length := axis.norm()
		if length < math.Max(80, 4*half.norm()) {
			continue
		}
		dir := contourPoint{axis.x / length, axis.y / length}
		if math.Abs(half.x*dir.x+half.y*dir.y) > 1 || c.minus(a).minus(d.minus(b)).norm() > math.Max(2, half.norm()) {
			continue
		}
		// Reject a folded contour whose far end crosses the support.
		if b.minus(a).x*(d.x-c.x)+b.minus(a).y*(d.y-c.y) <= 0 {
			continue
		}
		ends = append(ends, supportEnd{mid, dir, half, length})
	}
	return ends
}

// Intersect the forward ray with actual closed boundaries, never bounding
// boxes. Odd crossing parity means the end is already inside a filled part.
func (e supportEnd) gap(shapes [][]ink.Point, source int) float64 {
	best := math.Inf(1)
	for i, shape := range shapes {
		if i == source || !shape[0].Fill {
			continue
		}
		inside := false
		for j := 1; j < len(shape); j++ {
			a, b := vertex(shape[j-1]).minus(e.center), vertex(shape[j]).minus(e.center)
			h, k := e.dir.cross(a), e.dir.cross(b)
			// A ray may graze a tip or run along a polygon edge. Count
			// contact for distance without toggling inside/outside twice.
			if math.Abs(h) < 1e-8 {
				if dist := a.x*e.dir.x + a.y*e.dir.y; dist >= 0 {
					best = math.Min(best, dist)
				}
			}
			if (h > 0) == (k > 0) {
				continue
			}
			v := a.mix(b, h/(h-k))
			dist := v.x*e.dir.x + v.y*e.dir.y
			if dist >= 0 {
				inside = !inside
				best = math.Min(best, dist)
			}
		}
		if inside {
			return 0
		}
	}
	return best
}

func (e supportEnd) extension(gap float64, color string) json.RawMessage {
	point := func(t, side float64) string {
		return fmt.Sprintf("%.0f %.0f", e.center.x+t*e.dir.x+side*e.half.x, e.center.y+t*e.dir.y+side*e.half.y)
	}
	fill := e.half.norm() > 0
	path := "M " + point(0, 0) + " L " + point(gap, 0)
	if fill {
		path = "M " + point(0, -1) + " L " + point(0, 1) + " L " + point(gap, 1) + " L " + point(gap, -1) + " Z"
	}
	record, _ := json.Marshal(map[string]any{"path": path, "fill": fill, "color": color})
	return record
}
