package cascade

import "orb.local/core/ink"

// Coordinates are bounded integers. The signed area and orientation tests
// are exact in contourPoint's float64 arithmetic at this scale. At most 128
// vertices need checking, including the implicit last edge.
func simplePolygon(points []int) bool {
	n := len(points) / 2
	if n < 3 {
		return false
	}
	vertexAt := func(i int) contourPoint {
		k := 2 * (i % n)
		return contourPoint{float64(points[k]), float64(points[k+1])}
	}
	var area float64
	for i := range n {
		a, b := vertexAt(i), vertexAt(i+1)
		if a == b {
			return false
		}
		area += a.cross(b)
		// Adjacent edges may continue straight but cannot double back.
		ab, bc := b.minus(a), vertexAt(i+2).minus(b)
		if ab.cross(bc) == 0 && ab.x*bc.x+ab.y*bc.y < 0 {
			return false
		}
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue // Adjacent across the closing edge.
			}
			if polygonEdgesMeet(a, b, vertexAt(j), vertexAt(j+1)) {
				return false
			}
		}
	}
	return area != 0
}

// An inclusive intersection rejects a touch or collinear overlap between
// nonadjacent edges as well as a proper crossing.
func polygonEdgesMeet(a, b, c, d contourPoint) bool {
	separated := func(a, b, c, d float64) bool {
		return max(a, b) < min(c, d) || max(c, d) < min(a, b)
	}
	if separated(a.x, b.x, c.x, d.x) || separated(a.y, b.y, c.y, d.y) {
		return false
	}
	ab, cd := b.minus(a), d.minus(c)
	return ab.cross(c.minus(a))*ab.cross(d.minus(a)) <= 0 &&
		cd.cross(a.minus(c))*cd.cross(b.minus(c)) <= 0
}

// Validate a single rounded stroke without changing the points that form
// the streaming prefix. Typed polygons retain their simple boundary.
func visibleProjection(stroke []ink.Point, polygon bool) bool {
	if polygon {
		coords := make([]int, 0, 2*len(stroke))
		for i, p := range stroke {
			if i == 0 || p.X != stroke[i-1].X || p.Y != stroke[i-1].Y {
				coords = append(coords, p.X, p.Y)
			}
		}
		// The renderer repeats the first point to close the path.
		return len(coords) >= 8 && simplePolygon(coords[:len(coords)-2])
	}
	var area int
	for i := 1; i < len(stroke); i++ {
		a, b := stroke[i-1], stroke[i]
		if !stroke[0].Fill && (a.X != b.X || a.Y != b.Y) {
			return true
		}
		area += a.X*b.Y - b.X*a.Y
	}
	return area != 0 || stroke[0].Fill && hasWinding(stroke)
}

// Oppositely wound lobes can have zero signed area while both are visible.
// Under the native nonzero winding rule a closed path disappears only if
// every edge is retraced. Balance endpoints along each line so a return
// split into shorter segments cancels the same way as a single edge.
func hasWinding(stroke []ink.Point) bool {
	type endpoint struct{ x, y, dx, dy int }
	balance := make(map[endpoint]int)
	for i := 1; i < len(stroke); i++ {
		a, b := stroke[i-1], stroke[i]
		dx, dy := b.X-a.X, b.Y-a.Y
		if dx == 0 && dy == 0 {
			continue
		}
		// The signed GCD reverses with the edge, giving both directions
		// the same reduced slope, including verticals.
		g, r := dx, dy
		for r != 0 {
			g, r = r, g%r
		}
		dx, dy = dx/g, dy/g
		balance[endpoint{a.X, a.Y, dx, dy}]++
		balance[endpoint{b.X, b.Y, dx, dy}]--
	}
	for _, n := range balance {
		if n != 0 {
			return true
		}
	}
	return false
}
