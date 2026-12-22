package runtime

import (
	"fmt"
	"html"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"orb.local/core/ink"
)

// Grade the committed scene at the paint boundary, independently of tool
// receipts, model text and the number of contours used for each object.
func gradeOpening(t *testing.T, scene ink.Scene) {
	t.Helper()
	if path := os.Getenv("ORB_LAYERED_SVG"); path != "" {
		if !filepath.IsAbs(path) || filepath.Ext(path) != ".svg" {
			t.Fatal("ORB_LAYERED_SVG must be an absolute .svg file path")
		}
		if err := os.WriteFile(path, openingSVG(scene), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkOpening(scene); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(scene.Marks[1].Points, func(p ink.Point) bool { return p.Glyph != "" }) {
		t.Log("64 alternating squares, 32 opening symbols with correct sides, types and positions. Inspect rendered glyphs for visibility.")
	} else {
		t.Log("64 alternating squares, 32 visible occupied squares on the outer ranks, four empty ranks")
	}
}

// Follow OrbCanvasView's projection on the fake 1600 x 1000 display. Split
// moves before sampling so disconnected paths never create phantom pieces.
type openingPath struct {
	points []ink.Point
	color  string
	fill   bool
	width  int
	marker bool
}

func openingPaths(mark ink.Stroke) []openingPath {
	var paths []openingPath
	for i, p := range mark.Points {
		if i == 0 || p.Move {
			color := p.Color
			if color == "" {
				color = mark.Color
			}
			if !slices.Contains(ink.Colors(), color) {
				color = "blue"
			}
			paths = append(paths, openingPath{color: color, width: mark.Width, marker: mark.Tool == "marker"})
		}
		if mark.Square {
			p.X += 300
		} else {
			p.X = int(math.Round(float64(p.X) * 1.6))
		}
		path := &paths[len(paths)-1]
		path.points = append(path.points, p)
	}
	for i, p := range paths {
		a, b := p.points[0], p.points[len(p.points)-1]
		paths[i].fill = a.Fill && len(p.points) >= 4 && a.X == b.X && a.Y == b.Y
	}
	return paths
}

// Sample filled polygons by winding number and strokes by distance to
// each segment with round caps. Later paths occlude earlier ones.
func openingColor(paths []openingPath, x, y float64) string {
	for i := len(paths) - 1; i >= 0; i-- {
		path := paths[i]
		if path.points[0].Glyph != "" {
			// Symbol bounds are placement data. They never draw a diagonal
			// or provide evidence of ink coverage.
			continue
		}
		winding := 0
		for j, b := range path.points[1:] {
			a := path.points[j]
			dx, dy := float64(b.X-a.X), float64(b.Y-a.Y)
			u, v := x-float64(a.X), y-float64(a.Y)
			if path.fill {
				if v >= 0 && v < dy && dx*v > dy*u {
					winding++
				}
				if v < 0 && v >= dy && dx*v < dy*u {
					winding--
				}
			} else {
				f := min(1., max(0., (u*dx+v*dy)/max(1., dx*dx+dy*dy)))
				if math.Hypot(u-f*dx, v-f*dy) <= float64(path.width)/2 {
					return path.color
				}
			}
		}
		if winding != 0 {
			return path.color
		}
	}
	return ""
}

type openingQuad [4]image.Point

func (q openingQuad) at(u, v float64) (float64, float64) {
	weights := [4]float64{(1 - u) * (1 - v), u * (1 - v), u * v, (1 - u) * v}
	var x, y float64
	for i, p := range q {
		x += weights[i] * float64(p.X)
		y += weights[i] * float64(p.Y)
	}
	return x, y
}

// Reconstruct a grid from shared painted edges. The enclosing frame
// and unrelated ornaments have no matching neighbors. Use each cell's
// actual corners, so foreshortened rows need no uniform spacing assumption.
func openingGrid(board []openingPath) ([8][8]openingQuad, error) {
	return paintedGrid(board, 8, 8)
}

func paintedGrid(board []openingPath, columns, rows int) (grid [8][8]openingQuad, err error) {
	type edge [2]image.Point
	edges := map[edge]openingQuad{}
	var field openingQuad
	maxArea := 0
	for _, p := range board {
		if !p.fill || len(p.points) != 5 {
			continue
		}
		var q openingQuad
		start := 0
		for i, a := range p.points[:4] {
			if a.X+a.Y < p.points[start].X+p.points[start].Y {
				start = i
			}
		}
		for i := range q {
			a := p.points[(start+i)%4]
			q[i] = image.Pt(a.X, a.Y)
		}
		area := 0
		for i, a := range q {
			b := q[(i+1)%4]
			area += a.X*b.Y - a.Y*b.X
		}
		if area < 0 {
			q[1], q[3], area = q[3], q[1], -area
		}
		if area > maxArea {
			maxArea, field = area, q
		}
		for i, a := range q {
			edges[edge{a, q[(i+1)%4]}] = q
		}
	}
	for _, q := range edges {
		if _, ok := edges[edge{q[1], q[0]}]; ok {
			continue
		}
		if _, ok := edges[edge{q[0], q[3]}]; ok {
			continue
		}
		grid[0][0] = q
		complete := true
		for row := range rows {
			for col := range columns {
				if row == 0 && col == 0 {
					continue
				}
				var next openingQuad
				if col > 0 {
					prev := grid[row][col-1]
					next = edges[edge{prev[2], prev[1]}]
				} else {
					prev := grid[row-1][col]
					next = edges[edge{prev[3], prev[2]}]
				}
				if next == (openingQuad{}) || row > 0 && (grid[row-1][col][3] != next[0] || grid[row-1][col][2] != next[1]) {
					complete = false
					break
				}
				grid[row][col] = next
			}
			if !complete {
				break
			}
		}
		if complete {
			last := grid[rows-1][columns-1]
			_, extraColumn := edges[edge{last[2], last[1]}]
			_, extraRow := edges[edge{last[3], last[2]}]
			if extraColumn || extraRow {
				continue
			}
			return grid, nil
		}
	}
	if columns != 8 || rows != 8 {
		return grid, fmt.Errorf("no %d by %d tiled field", columns, rows)
	}
	// Another valid representation paints a solid field and only 32
	// contrasting squares. Sample the field, still checking every cell.
	if maxArea == 0 {
		return grid, fmt.Errorf("no painted board")
	}
	for r := range 8 {
		for c := range 8 {
			for i, d := range []image.Point{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
				x, y := field.at(float64(c+d.X)/8, float64(r+d.Y)/8)
				grid[r][c][i] = image.Pt(int(math.Round(x)), int(math.Round(y)))
			}
		}
	}
	return grid, nil
}

func (q openingQuad) contains(x, y float64) bool {
	for i, a := range q {
		d := q[(i+1)%4].Sub(a)
		if float64(d.X)*(y-float64(a.Y)) < float64(d.Y)*(x-float64(a.X)) {
			return false
		}
	}
	return true
}

// Use only the committed code points and projected locations. An SVG
// viewer or the native host must separately verify font and contrast.
type paintedSymbol struct {
	glyph  rune
	color  string
	bounds image.Rectangle
}

type paintedPosition [8][8]paintedSymbol

func readPaintedSymbols(grid [8][8]openingQuad, paths []openingPath) (got paintedPosition, err error) {
	for _, path := range paths {
		a := path.points[0]
		if a.Glyph == "" {
			continue
		}
		if len(path.points) != 2 || utf8.RuneCountInString(a.Glyph) != 1 {
			return got, fmt.Errorf("expected one symbol with two bounding points")
		}
		b := path.points[1]
		if a.X >= b.X || a.Y >= b.Y {
			return got, fmt.Errorf("invalid symbol bounds")
		}
		x, y := float64(a.X+b.X)/2, float64(a.Y+b.Y)/2
		found := false
		for row, cells := range grid {
			for col, q := range cells {
				if q == (openingQuad{}) {
					continue
				}
				cx, cy := q.at(.5, .5)
				// Reject centers near a boundary in either view.
				if !q.contains(cx+1.5*(x-cx), cy+1.5*(y-cy)) {
					continue
				}
				if found || got[row][col].glyph != 0 {
					return got, fmt.Errorf("overlapping symbols at %d,%d", col, row)
				}
				glyph, _ := utf8.DecodeRuneInString(a.Glyph)
				got[row][col] = paintedSymbol{glyph, path.color, image.Rect(a.X, a.Y, b.X, b.Y)}
				found = true
			}
		}
		if !found {
			return got, fmt.Errorf("symbol is not centered in a square")
		}
	}
	return got, nil
}

func checkOpeningSymbols(grid [8][8]openingQuad, paths []openingPath) error {
	got, err := readPaintedSymbols(grid, paths)
	if err != nil {
		return err
	}
	// Both orientations are legal. A rotation swaps the king and queen
	// files along with the two sides.
	ranks := [8]string{0: "♜♞♝♛♚♝♞♜", 1: "♟♟♟♟♟♟♟♟", 6: "♙♙♙♙♙♙♙♙", 7: "♖♘♗♕♔♗♘♖"}
	rotated := got[0][0].glyph == '♖'
	for r, rank := range ranks {
		var want [8]rune
		copy(want[:], []rune(rank))
		for c, piece := range want {
			row, col := r, c
			if rotated {
				row, col = 7-r, 7-c
			}
			if got[row][col].glyph != piece {
				return fmt.Errorf("incorrect opening symbol at %d,%d: got %U, want %U", col, row, got[row][col].glyph, piece)
			}
		}
	}
	return nil
}

func checkOpening(scene ink.Scene) error {
	if scene.Preview != nil || len(scene.Marks) != 2 || len(scene.Marks[0].Points) == 0 {
		return fmt.Errorf("expected a committed board and an overlay")
	}
	board, pieces := openingPaths(scene.Marks[0]), openingPaths(scene.Marks[1])
	grid, err := openingGrid(board)
	if err != nil {
		return err
	}
	corners := openingQuad{grid[0][0][0], grid[0][7][1], grid[7][7][2], grid[7][0][3]}
	symbols := false
	for _, path := range pieces {
		for i, p := range path.points {
			if !corners.contains(float64(p.X), float64(p.Y)) {
				return fmt.Errorf("piece extends beyond the board")
			}
			if p.Glyph != "" {
				if i != 0 {
					return fmt.Errorf("symbol outside path start")
				}
				symbols = true
			}
		}
	}
	if symbols {
		if err := checkOpeningSymbols(grid, pieces); err != nil {
			return err
		}
	}
	var colors [2]string
	var failures []string
	for row := range 8 {
		for col := range 8 {
			// Ignore grid lines. Require 80% of the interior to match
			// the checker pattern and a visible change for hand-drawn pieces.
			samples := make(map[string]int)
			changed, central := 0, 0
			for sy := range 10 {
				for sx := range 10 {
					x, y := grid[row][col].at(.095+.09*float64(sx), .095+.09*float64(sy))
					base := openingColor(board, x, y)
					samples[base]++
					if over := openingColor(pieces, x, y); over != "" && over != base {
						changed++
						if sx >= 2 && sx < 8 && sy >= 2 && sy < 8 {
							central++
						}
					}
				}
			}
			parity := (row + col) % 2
			if row == 0 && col < 2 {
				for color, n := range samples {
					if n >= 80 {
						colors[parity] = color
					}
				}
			}
			switch {
			case colors[parity] == "" || samples[colors[parity]] < 80 || colors[0] == colors[1]:
				failures = append(failures, fmt.Sprintf("uneven board at %d,%d", col, row))
			case changed > 90:
				failures = append(failures, fmt.Sprintf("covered square at %d,%d", col, row))
			case !symbols && (row < 2 || row >= 6) && (changed < 5 || central < 2):
				failures = append(failures, fmt.Sprintf("missing visible piece at %d,%d", col, row))
			case row >= 2 && row < 6 && changed > 0:
				failures = append(failures, fmt.Sprintf("occupied middle at %d,%d", col, row))
			}
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("%d incorrect squares (zero-based column,row): %s", len(failures), strings.Join(failures, ", "))
	}
	return nil
}

// Synthetic fixtures only. CSS colors approximate AppKit system colors.
// Inspect silhouettes and piece identities separately from the layout check.
func openingSVG(scene ink.Scene) []byte {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1600 1000" stroke-linejoin="round" stroke-linecap="round">`)
	for _, mark := range scene.Marks {
		for _, p := range openingPaths(mark) {
			color := p.color
			if color == "mint" {
				color = "mediumaquamarine"
			}
			if len(p.points) == 2 && p.points[0].Glyph != "" {
				a, z := p.points[0], p.points[1]
				outline := "none"
				switch color {
				case "black":
					outline = "white"
				case "white":
					outline = "black"
				}
				size := min(z.X-a.X, z.Y-a.Y)
				fmt.Fprintf(&b, `<text font-family="Apple Symbols, DejaVu Sans, serif" stroke="%s" stroke-width="%.3f" x="%g" y="%g" font-size="%d" fill="%s" text-anchor="middle" dominant-baseline="central">%s</text>`,
					outline, min(1.5, float64(size)/48), float64(a.X+z.X)/2, float64(a.Y+z.Y)/2, size, color, html.EscapeString(a.Glyph))
				continue
			}
			if p.fill {
				fmt.Fprintf(&b, `<polygon fill="%s"`, color)
			} else {
				fmt.Fprintf(&b, `<polyline fill="none" stroke="%s" stroke-width="%d"`, color, p.width)
			}
			if p.marker {
				b.WriteString(` opacity="0.35"`)
			}
			b.WriteString(` points="`)
			for _, point := range p.points {
				fmt.Fprintf(&b, "%d,%d ", point.X, point.Y)
			}
			b.WriteString("\"/>\n")
		}
	}
	b.WriteString("</svg>")
	return []byte(b.String())
}

func openingRect(x, y, w int, color string, fill bool) []ink.Point {
	return []ink.Point{{X: x, Y: y, Move: true, Color: color, Fill: fill}, {X: x + w, Y: y}, {X: x + w, Y: y + w}, {X: x, Y: y + w}, {X: x, Y: y}}
}
func openingFixture() (ink.Stroke, ink.Stroke) {
	// Occluded board tiles, disconnected subpaths and outlined pieces
	// exercise both paint modes. Positions, not particular glyphs, matter.
	board := ink.Stroke{Square: true, Tool: "pen", Points: openingRect(100, 100, 800, "white", true)}
	pieces := ink.Stroke{Square: true, Tool: "pen", Width: 8}
	for row := range 8 {
		for col := range 8 {
			x, y := 100+100*col, 100+100*row
			if (row+col)%2 == 1 {
				board.Points = append(board.Points, openingRect(x, y, 100, "black", true)...)
			}
			if row < 2 {
				pieces.Points = append(pieces.Points, openingRect(x+25, y+25, 50, "blue", true)...)
			}
			if row >= 6 {
				pieces.Points = append(pieces.Points, openingRect(x+25, y+25, 50, "red", false)...)
			}
		}
	}
	return board, pieces
}

func TestOpeningLayoutGrader(t *testing.T) {
	board, pieces := openingFixture()
	scene := ink.Scene{Marks: []ink.Stroke{board, pieces}}
	if err := checkOpening(scene); err != nil {
		t.Fatal(err)
	}
	svg := string(openingSVG(scene))
	if !strings.Contains(svg, `points="400,100 1200,100`) || !strings.Contains(svg, `stroke="red"`) {
		t.Fatal("SVG lost square projection or outline")
	}
	for name, mutate := range map[string]func(*ink.Stroke, *ink.Stroke){
		"wrong tile":          func(b, p *ink.Stroke) { b.Points = b.Points[:len(b.Points)-5] },
		"missing piece":       func(b, p *ink.Stroke) { p.Points = p.Points[5:] },
		"same as square":      func(b, p *ink.Stroke) { p.Points[0].Color = "white" },
		"middle occupied":     func(b, p *ink.Stroke) { p.Points = append(p.Points, openingRect(425, 425, 50, "blue", true)...) },
		"off board":           func(b, p *ink.Stroke) { p.Points = append(p.Points, openingRect(25, 25, 50, "blue", true)...) },
		"square painted over": func(b, p *ink.Stroke) { p.Points = append(p.Points, openingRect(100, 100, 100, "blue", true)...) },
		"projection lost":     func(b, p *ink.Stroke) { p.Square = false },
	} {
		t.Run(name, func(t *testing.T) {
			b, p := board, pieces
			b.Points, p.Points = slices.Clone(b.Points), slices.Clone(p.Points)
			mutate(&b, &p)
			if err := checkOpening(ink.Scene{Marks: []ink.Stroke{b, p}}); err == nil {
				t.Fatal("incorrect layout accepted")
			}
		})
	}
}

func TestOpeningPerspectiveGrader(t *testing.T) {
	// Uneven rank spacing, a thick unrelated frame and a board whose
	// near edge is twice as wide as its far edge.
	shape := func(p *ink.Stroke, color string, points ...image.Point) {
		for i, v := range append(points, points[0]) {
			p.Points = append(p.Points, ink.Point{X: v.X, Y: v.Y, Move: i == 0, Fill: i == 0, Color: color})
		}
	}
	board, pieces := ink.Stroke{Square: true}, ink.Stroke{Square: true}
	shape(&board, "brown", image.Pt(40, 110), image.Pt(960, 110), image.Pt(960, 890), image.Pt(40, 890))
	vertex := func(c, r int) image.Point { return image.Pt(500+(c-4)*(48+2*r+r*r/2), 150+30*r+7*r*r) }
	for row := range 8 {
		for col := range 8 {
			a, b, c, d := vertex(col, row), vertex(col+1, row), vertex(col+1, row+1), vertex(col, row+1)
			shape(&board, []string{"gray", "white"}[(row+col)%2], a, b, c, d)
			if row < 2 || row >= 6 {
				m := a.Add(b).Add(c).Add(d).Div(4)
				r := 10 + row
				shape(&pieces, "black", m.Add(image.Pt(-r, -r)), m.Add(image.Pt(r, -r)), m.Add(image.Pt(r, r)), m.Add(image.Pt(-r, r)))
			}
		}
	}
	if err := checkOpening(ink.Scene{Marks: []ink.Stroke{board, pieces}}); err != nil {
		t.Fatal(err)
	}
	shape(&pieces, "red", image.Pt(110, 180), image.Pt(150, 180), image.Pt(110, 205))
	if err := checkOpening(ink.Scene{Marks: []ink.Stroke{board, pieces}}); err == nil {
		t.Fatal("accepted a piece on the frame")
	}
}

func TestOpeningSymbols(t *testing.T) {
	board, _ := openingFixture()
	makeScene := func(points []ink.Point) ink.Scene {
		return ink.Scene{Marks: []ink.Stroke{board, {Tool: "pen", Width: 6, Square: true, Points: points}}}
	}
	var symbols []ink.Point
	for row, rank := range [8]string{0: "♜♞♝♛♚♝♞♜", 1: "♟♟♟♟♟♟♟♟", 6: "♙♙♙♙♙♙♙♙", 7: "♖♘♗♕♔♗♘♖"} {
		for col, g := range []rune(rank) {
			x, y := 110+100*col, 110+100*row
			color := "black"
			if row > 1 {
				color = "white"
			}
			symbols = append(symbols, ink.Point{X: x, Y: y, Move: true, Color: color, Glyph: string(g)}, ink.Point{X: x + 80, Y: y + 80})
		}
	}
	if err := checkOpening(makeScene(symbols)); err != nil {
		t.Fatal(err)
	}
	rotated := slices.Clone(symbols)
	for i := range symbols {
		rotated[i].X, rotated[i].Y = 1000-symbols[i^1].X, 1000-symbols[i^1].Y
	}
	if err := checkOpening(makeScene(rotated)); err != nil {
		t.Fatal(err)
	}
	svg := string(openingSVG(makeScene(symbols)))
	if strings.Count(svg, "<text ") != 32 || !strings.Contains(svg, `x="450" y="150"`) || !strings.Contains(svg, `>♜</text>`) || strings.Contains(svg, "<polyline") {
		t.Fatal("incorrect symbol export")
	}
	if openingColor(openingPaths(makeScene(symbols).Marks[1]), 450, 150) != "" {
		t.Fatal("glyph bounds sampled as painted pixels")
	}
	overlap := slices.Clone(symbols)
	duplicate := slices.Clone(symbols[56:58])
	duplicate[0].Color = "red"
	if err := checkOpening(makeScene(append(overlap, duplicate...))); err == nil {
		t.Fatal("accepted a repainted king over the original")
	}
	for name, mutate := range map[string]func([]ink.Point){
		"pawns on all ranks": func(p []ink.Point) {
			for i := 0; i < len(p); i += 2 {
				p[i].Glyph = "♟"
				if i >= 32 {
					p[i].Glyph = "♙"
				}
			}
		},
		"wrong side":             func(p []ink.Point) { p[0].Glyph = "♖" },
		"wrong type":             func(p []ink.Point) { p[0].Glyph = "♞" },
		"swapped king and queen": func(p []ink.Point) { p[6].Glyph, p[8].Glyph = p[8].Glyph, p[6].Glyph },
		"duplicate square":       func(p []ink.Point) { copy(p[:2], p[2:4]) },
		"multiple runes":         func(p []ink.Point) { p[0].Glyph = "♜♖" },
		"middle occupied":        func(p []ink.Point) { p[0].Y += 300; p[1].Y += 300 },
		"missing glyph":          func(p []ink.Point) { p[0].Glyph = "" },
		"zero area":              func(p []ink.Point) { p[1].X = p[0].X },
	} {
		t.Run(name, func(t *testing.T) {
			p := slices.Clone(symbols)
			mutate(p)
			if err := checkOpening(makeScene(p)); err == nil {
				t.Fatal("accepted incorrect symbol placement")
			}
		})
	}
}
