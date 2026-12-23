package cascade

import (
	"strconv"
	"strings"
)

// Choose exactly one coordinate frame. Relations are resolved against this
// catalog, before any mutation. A gap is measured in empty cells on a grid
// and in design units between bounding edges on a free canvas.
func (c *objectCatalog) position(o *inkObject, d objectDelta) bool {
	switch {
	case d.Shift != "" || d.Distance != 0:
		if d.Relation != "" || d.ToID != 0 || d.Gap != 0 || d.Row != 0 || d.Column != 0 || d.Cell != "" || d.X != nil || d.Y != nil || d.Distance < 1 || d.Distance > 1000 {
			return false
		}
		x, y := o.X, o.Y
		if o.Cell != "" {
			x, y = o.Column, o.Row
		}
		switch d.Shift {
		case "up":
			y -= d.Distance
		case "down":
			y += d.Distance
		case "left":
			x -= d.Distance
		case "right":
			x += d.Distance
		default:
			return false
		}
		if o.Cell != "" {
			return o.place(c.grid, x, y)
		}
		return o.translate(x, y)
	case d.Relation != "" || d.ToID != 0 || d.Gap != 0:
		if d.ToID == o.ID || d.Cell != "" || d.Row != 0 || d.Column != 0 || d.X != nil || d.Y != nil || d.Gap < 0 || d.Gap > 1000 {
			return false
		}
		for _, ref := range c.Objects {
			if ref.ID == d.ToID && (ref.Cell == "") == (o.Cell == "") {
				return o.relative(c.grid, ref, d.Relation, d.Gap)
			}
		}
		return false
	case d.Cell != "":
		if o.Cell == "" || d.Row != 0 || d.Column != 0 || d.X != nil || d.Y != nil {
			return false
		}
		for col := 1; col <= c.Columns; col++ {
			for row := 1; row <= c.Rows; row++ {
				if strings.EqualFold(d.Cell, cellName(col, c.Rows+1-row)) {
					return o.place(c.grid, col, row)
				}
			}
		}
		return false
	case d.Column != 0 || d.Row != 0:
		return o.Cell != "" && d.X == nil && d.Y == nil && o.place(c.grid, d.Column, d.Row)
	case d.X != nil || d.Y != nil:
		return o.Cell == "" && d.X != nil && d.Y != nil && o.translate(*d.X, *d.Y)
	default:
		return true
	}
}

func (o *inkObject) relative(g *tileGrid, ref inkObject, relation string, gap int) bool {
	x, y := ref.X, ref.Y
	// The midpoint rounds down for odd extents, so preserve each side's
	// exact distance to the center when aligning opposing edges.
	left := ref.Width/2 + (o.Width+1)/2 + gap
	right := (ref.Width+1)/2 + o.Width/2 + gap
	above := ref.Height/2 + (o.Height+1)/2 + gap
	below := (ref.Height+1)/2 + o.Height/2 + gap
	if o.Cell != "" {
		x, y = ref.Column, ref.Row
		left, right, above, below = gap+1, gap+1, gap+1, gap+1
	}
	switch relation {
	case "left":
		x -= left
	case "right":
		x += right
	case "above":
		y -= above
	case "below":
		y += below
	case "center":
		if gap != 0 {
			return false
		}
	default:
		return false
	}
	if o.Cell != "" {
		return o.place(g, x, y)
	}
	return o.translate(x, y)
}

// Preserve the original curve commands. Only absolute coordinate pairs
// translate. Arc radii, rotation and flags remain in their own units.
// Input has already passed contourPath; project the result again on commit.
func (o *inkObject) translate(x, y int) bool {
	return o.transform(x, y, 1)
}

// Scale the retained outline about its measured center. Arc radii scale
// uniformly, while rotation, sweep and large-arc flags keep their values.
func (o *inkObject) transform(x, y int, scale float64) bool {
	if x < 0 || x > 1000 || y < 0 || y > 1000 {
		return false
	}
	if x == o.X && y == o.Y && scale == 1 {
		return true
	}
	dx, dy := float64(x)-scale*float64(o.X), float64(y)-scale*float64(o.Y)
	reader := pathReader(o.path)
	var out strings.Builder
	var op byte
	index := 0
	for {
		reader = pathReader(strings.TrimLeft(string(reader), ", \t\r\n"))
		if reader == "" {
			break
		}
		if out.Len() != 0 {
			out.WriteByte(' ')
		}
		if strings.ContainsRune("MLQCAZz", rune(reader[0])) {
			op, reader, index = reader[0], reader[1:], 0
			out.WriteByte(op)
			continue
		}
		v, ok := reader.number()
		if !ok {
			return false
		}
		switch {
		case op == 'A':
			switch index % 7 {
			case 0, 1:
				v *= scale
			case 5:
				v = v*scale + dx
			case 6:
				v = v*scale + dy
			}
		case index%2 == 0:
			v = v*scale + dx
		default:
			v = v*scale + dy
		}
		if v < 0 || v > 1000 {
			return false
		}
		out.WriteString(strconv.FormatFloat(v, 'f', -1, 64))
		index++
	}
	if out.Len() > 2048 {
		return false
	}
	o.X, o.Y, o.path = x, y, out.String()
	o.primitivePointsJSON = ""
	return true
}

// The address grammar is ASCII column letters followed by decimal digits.
// Adjacent scripts need no spaces. A suffix of a longer column or a prefix
// of a longer row is never evidence for a different cell.
func quotedCell(text, cell string) bool {
	if cell == "" {
		return false
	}
	column := func(ch byte) bool { return ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' }
	digit := func(ch byte) bool { return ch >= '0' && ch <= '9' }
	i := 0
	for i < len(cell) && column(cell[i]) {
		i++
	}
	if i == 0 || i == len(cell) || cell[i] == '0' {
		return false
	}
	for ; i < len(cell); i++ {
		if !digit(cell[i]) {
			return false
		}
	}
	for start := 0; start+len(cell) <= len(text); start++ {
		end := start + len(cell)
		if start > 0 && (column(text[start-1]) || digit(text[start-1])) || end < len(text) && (column(text[end]) || digit(text[end])) {
			continue
		}
		if strings.EqualFold(text[start:end], cell) {
			return true
		}
	}
	return false
}
