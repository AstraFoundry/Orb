package cascade

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

const maxPrimitiveValues = 256 // 128 pairs still fit the 2048-byte path after translation.

func primitiveKinds() []string {
	return []string{"circle", "rect", "square", "line", "arc", "polyline", "polygon"}
}

// json.Unmarshal into []int would silently convert a missing coordinate
// expressed as null into a point on the top or left edge.
type primitivePoints []int

func (p *primitivePoints) UnmarshalJSON(raw []byte) error {
	var values []*int
	if err := json.Unmarshal(raw, &values); err != nil {
		return fmt.Errorf("decode primitive coordinates: %w", err)
	}
	if len(values) < 3 || len(values) > maxPrimitiveValues {
		return fmt.Errorf("invalid primitive coordinate count")
	}
	points := make(primitivePoints, len(values))
	for i, v := range values {
		if v == nil {
			return fmt.Errorf("missing primitive coordinate")
		}
		points[i] = *v
	}
	*p = points
	return nil
}

// Use Skydive's shape and argument order. Orb's existing absolute contour
// grammar keeps the same edit, preview and rendering rules for each shape.
func primitivePath(kind string, points []int, fill bool) (string, bool) {
	if len(points) < 3 || len(points) > maxPrimitiveValues {
		return "", false
	}
	for _, v := range points {
		if v < 0 || v > 1000 {
			return "", false
		}
	}
	x, y := points[0], points[1]
	closed := kind == "polygon" || kind == "polyline" && fill
	switch kind {
	case "square":
		if len(points) != 3 || points[2] < 1 || max(x, y)+points[2] > 1000 {
			return "", false
		}
		// One side length enforces equal extents without asking the
		// provider to compute two independently rounded endpoints.
		points = []int{x, y, x + points[2], y + points[2]}
		fallthrough
	case "rect":
		if len(points) != 4 || x >= points[2] || y >= points[3] {
			return "", false
		}
		x1, y1 := points[2], points[3]
		return fmt.Sprintf("M %d %d L %d %d L %d %d L %d %d Z", x, y, x1, y, x1, y1, x, y1), true
	case "circle":
		r := points[2]
		if len(points) != 3 || r == 0 || r > min(x, y, 1000-x, 1000-y) {
			return "", false
		}
		return fmt.Sprintf("M %d %d A %d %d 0 0 1 %d %d A %d %d 0 0 1 %d %d Z", x+r, y, r, r, x-r, y, r, r, x+r, y), true
	case "arc":
		if fill || len(points) != 5 || points[2] == 0 || points[3] > 360 || points[4] > 360 {
			return "", false
		}
		points = primitiveArc(x, y, points[2], points[3], points[4])
	case "line":
		if fill || len(points) != 4 {
			return "", false
		}
	case "polyline", "polygon":
		if len(points)%2 != 0 {
			return "", false
		}
		if closed {
			// Orb's polygon closes implicitly. A polyline can describe an
			// open stroke, so a fill requires an explicit return to its start.
			if n := len(points); points[n-2] == x && points[n-1] == y {
				points = points[:n-2]
			} else if kind == "polyline" {
				return "", false
			}
			if !simplePolygon(points) {
				return "", false
			}
		}
	default:
		return "", false
	}
	if len(points) < 4 {
		return "", false
	}
	var path strings.Builder
	fmt.Fprintf(&path, "M %d %d", points[0], points[1])
	start := path.Len()
	for i := 2; i < len(points); i += 2 {
		if points[i] != points[i-2] || points[i+1] != points[i-1] {
			fmt.Fprintf(&path, " L %d %d", points[i], points[i+1])
		}
	}
	if path.Len() == start {
		return "", false
	}
	if closed {
		path.WriteString(" Z")
	}
	return path.String(), true
}

// Clockwise from the positive x axis, wrapping through zero if needed.
// Sample at the same 32 divisions per revolution as pathReader.arc. Include
// both endpoints and all crossed extrema so no excursion can hide between
// samples. Only the visible sweep needs to fit inside the design grid.
func primitiveArc(cx, cy, radius, start, end int) []int {
	if end < start {
		end += 360
	}
	const step = 360.0 / 32
	var points []int
	for a := float64(start); ; a = min(float64(end), (math.Floor(a/step)+1)*step) {
		sin, cos := math.Sincos(math.Mod(a, 360) * math.Pi / 180)
		x := float64(cx) + float64(radius)*cos
		y := float64(cy) + float64(radius)*sin
		if x < -1e-7 || x > 1000.0000001 || y < -1e-7 || y > 1000.0000001 {
			return nil
		}
		points = append(points, int(math.Round(x)), int(math.Round(y)))
		if a == float64(end) {
			return points
		}
	}
}
