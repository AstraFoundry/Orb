package cascade

// Keep the original absolute contour. Like Skydive's separate identified
// shape and annotation frames (ADR 061), an observed location is additional
// evidence. It cannot change the shape's authoring units or split its path.
// Use the same rounded, clockwise cell vertices as tileContour. Accept a
// cell only when the entire sampled bounding box lies in it unambiguously.
func (o *inkObject) observeCell(g *tileGrid) {
	o.Cell, o.Row, o.Column, o.RowFromBottom, o.absoluteCell = "", 0, 0, 0, false
	if g == nil {
		return
	}
	b := o.freeBounds()
	if b == nil {
		return
	}
	point := func(col, row int) contourPoint {
		x, y := g.at(float64(col), float64(row))
		return contourPoint{float64(x), float64(y)}
	}
	var col, row int
	for y := 0; y < g.rows; y++ {
		for x := 0; x < g.columns; x++ {
			vertices := [4]contourPoint{point(x, y), point(x+1, y), point(x+1, y+1), point(x, y+1)}
			if !clockwiseCell(vertices) || !b.inside(vertices) {
				continue
			}
			if col != 0 {
				return
			}
			col, row = x+1, y+1
		}
	}
	if col != 0 {
		o.setAddress(g, col, row)
		o.absoluteCell = true
	}
}

func (b freeBounds) inside(vertices [4]contourPoint) bool {
	for i, a := range vertices {
		d := vertices[(i+1)%len(vertices)].minus(a)
		for _, x := range [2]int{b.Left, b.Right} {
			for _, y := range [2]int{b.Top, b.Bottom} {
				if d.cross((contourPoint{float64(x), float64(y)}).minus(a)) < 0 {
					return false
				}
			}
		}
	}
	return true
}

// A cell displacement preserves the measured offset within the source.
// Never scale or snap a contour to force it into a smaller destination.
func (o *inkObject) moveAbsoluteCell(g *tileGrid, col, row int) bool {
	x, y := g.at(float64(o.Column)-0.5, float64(o.Row)-0.5)
	tx, ty := g.at(float64(col)-0.5, float64(row)-0.5)
	return o.moveFree(g, o.X+tx-x, o.Y+ty-y) && o.Column == col && o.Row == row
}

func (o *inkObject) moveFree(g *tileGrid, x, y int) bool {
	if !o.translate(x, y) {
		return false
	}
	o.observeCell(g)
	return true
}
