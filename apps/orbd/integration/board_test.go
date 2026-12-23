package integration

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"orb.local/core/ink"
)

// Test-only oracle. Resolve cell boundaries from the first painted layer,
// independently of the planner's grid or the trace's translation receipt.
type cell struct{ x, y int }
type position map[cell]string

func observed(scene ink.Scene, cols, rows int) (position, error) {
	if len(scene.Marks) == 0 {
		return nil, errors.New("no board")
	}
	board := scene.Marks[0]
	var x, y []int
	for _, p := range board.Points {
		x = append(x, 2*p.X)
		y = append(y, 2*p.Y)
	}
	slices.Sort(x)
	slices.Sort(y)
	x, y = slices.Compact(x), slices.Compact(y)
	if len(x) != cols+1 || len(y) != rows+1 {
		return nil, fmt.Errorf("board measures %dx%d, want %dx%d", len(x)-1, len(y)-1, cols, rows)
	}
	out := position{}
	for _, mark := range scene.Marks {
		if mark.Square != board.Square {
			return nil, errors.New("misaligned projection")
		}
	}
	for _, s := range symbols(scene) {
		i, edgeX := slices.BinarySearch(x, s.x)
		j, edgeY := slices.BinarySearch(y, s.y)
		loc := cell{i, rows - j + 1}
		if edgeX || edgeY || i < 1 || j < 1 || i > cols || j > rows || out[loc] != "" {
			return nil, fmt.Errorf("off-grid or occupied cell %v", loc)
		}
		out[loc] = s.kind
	}
	return out, nil
}

func checkPosition(name string, n int, effect string, before, after ink.Scene) error {
	cols, rows := 8, 8
	switch name {
	case "lighting", "itinerary", "studio", "tidal", "twin":
		cols, rows = 4, 4
	case "depot":
		cols, rows = 3, 3
	case "markers":
		cols, rows = 4, 3
	case "tokens", "signals":
		cols, rows = 5, 3
	}
	pos, err := observed(after, cols, rows)
	if err != nil {
		return err
	}
	if effect == "create" || effect == "style" {
		return nil
	}
	switch name {
	case "tidal", "twin":
		return checkGauge(name, n, after)
	case "studio":
		return checkStudio(n, pos, after)
	case "signals":
		return checkSignals(n, after)
	case "lighting", "itinerary":
		first, second, pa, pb := "♦", "●", "purple", "yellow"
		a, b := cell{1, 4}, cell{4, 1}
		if name == "lighting" {
			if n >= 3 && n != 10 {
				a.x = 3
			}
			if n >= 8 {
				b = cell{3, 3}
			}
		} else {
			first, second, pa, pb = "✈", "☎", "red", "blue"
			a, b = cell{1, 1}, cell{4, 4}
			if n >= 3 {
				a.x = 2
			}
			if n >= 4 {
				a.x = 3
			}
			if n >= 7 {
				b = cell{3, 2}
			}
			if n >= 10 {
				a = cell{2, 2}
			}
			if n >= 11 {
				a.x = 1
			}
		}
		if len(pos) != 2 || pos[a] != first || pos[b] != second {
			return fmt.Errorf("expected %s at %v and %s at %v, got %v", first, a, second, b, pos)
		}
		for _, item := range symbols(after) {
			if item.kind == first && item.color != pa || item.kind == second && item.color != pb {
				return fmt.Errorf("unexpected paint on %s: %s", item.kind, item.color)
			}
		}
	case "depot":
		anchor, sun := cell{1, 1}, cell{3, 3}
		if n >= 3 {
			anchor.x = 2
		}
		if n >= 8 {
			sun = cell{2, 2}
		}
		if len(pos) != 2 || pos[anchor] != "⚓" || pos[sun] != "☀" {
			return fmt.Errorf("expected anchor at %v and sun at %v, got %v", anchor, sun, pos)
		}
		for _, item := range symbols(after) {
			if item.kind == "⚓" && item.color != "blue" || item.kind == "☀" && item.color != "orange" {
				return fmt.Errorf("unexpected paint on %s: %s", item.kind, item.color)
			}
		}
	case "markers":
		star, umbrella := cell{1, 1}, cell{3, 1}
		if n >= 3 {
			star.y = 2
		}
		if n >= 4 {
			umbrella.y = 2
		}
		if n >= 9 {
			star.x = 2
		}
		if len(pos) != 2 || pos[star] != "★" || pos[umbrella] != "☂" {
			return fmt.Errorf("expected star at %v, umbrella at %v, got %v", star, umbrella, pos)
		}
	case "tokens":
		heart, star := cell{1, 1}, cell{5, 1}
		if n >= 3 {
			heart.y = 2
		}
		if n >= 4 {
			star.y = 2
		}
		if n >= 8 {
			star.x = 4
		}
		if len(pos) != 2 || pos[heart] != "♥" || pos[star] != "★" {
			return fmt.Errorf("expected heart at %v, star at %v, got %v", heart, star, pos)
		}
	default:
		if effect == "opening" {
			rows := []string{"♖♘♗♕♔♗♘♖", "♙♙♙♙♙♙♙♙", "", "", "", "", "♟♟♟♟♟♟♟♟", "♜♞♝♛♚♝♞♜"}
			for j, row := range rows {
				for i, piece := range []rune(row) {
					loc := cell{i + 1, j + 1}
					if pos[cell{1, 1}] == "♜" {
						loc = cell{9 - loc.x, 9 - loc.y}
					}
					if pos[loc] != string(piece) {
						return fmt.Errorf("unexpected opening at %v", loc)
					}
				}
			}
		}
		if effect == "white" || effect == "black" {
			prev, err := observed(before, cols, rows)
			if err != nil {
				return err
			}
			return checkDisplacement(prev, pos)
		}
	}
	return nil
}

// In these three half-moves an unchanged population excludes captures.
// Test displacement, path clearance and the side of each pawn. This is
// deliberately a test fixture, not a chess engine or production policy.
func checkDisplacement(prev, next position) error {
	var from, to cell
	for loc := range prev {
		if next[loc] == "" {
			from = loc
		}
	}
	for loc := range next {
		if prev[loc] == "" {
			to = loc
		}
	}
	dx, dy := to.x-from.x, to.y-from.y
	ax, ay := max(dx, -dx), max(dy, -dy)
	piece := prev[from]
	bad := fmt.Errorf("invalid move %s from %v to %v", piece, from, to)
	if piece == "" || piece != next[to] {
		return bad
	}
	switch piece {
	case "♘", "♞":
		if ax*ay != 2 {
			return bad
		}
		return nil
	case "♙", "♟":
		forward, start := 1, 2
		if (piece == "♟") != (prev[cell{1, 1}] == "♜") {
			forward, start = -1, 7
		}
		if dx != 0 || (dy != forward && (from.y != start || dy != 2*forward)) {
			return bad
		}
	case "♖", "♜":
		if ax*ay != 0 {
			return bad
		}
	case "♗", "♝":
		if ax != ay {
			return bad
		}
	case "♕", "♛":
		if ax != ay && ax*ay != 0 {
			return bad
		}
	case "♔", "♚":
		if max(ax, ay) != 1 {
			return bad
		}
	default:
		return bad
	}
	dist := max(ax, ay)
	for j := 1; j < dist; j++ {
		if prev[cell{from.x + j*dx/dist, from.y + j*dy/dist}] != "" {
			return bad
		}
	}
	return nil
}

func TestOpeningMotionOracle(t *testing.T) {
	for _, tc := range []struct {
		to cell
		ok bool
	}{{cell{7, 3}, false}, {cell{6, 3}, true}} {
		err := checkDisplacement(position{{7, 1}: "♘"}, position{tc.to: "♘"})
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
	}
}

func TestObservationRefusesMissingAndDuplicateSymbols(t *testing.T) {
	scene := ink.Scene{Marks: []ink.Stroke{{Points: []ink.Point{{X: 0, Y: 0}, {X: 100, Y: 100}}}}}
	scene.Marks = append(scene.Marks, ink.Stroke{Points: []ink.Point{{X: 20, Y: 20, Glyph: "★"}, {X: 80, Y: 80}}})
	if p, err := observed(scene, 1, 1); err != nil || p[cell{1, 1}] != "★" {
		t.Fatal(p, err)
	}
	scene.Marks = append(scene.Marks, scene.Marks[1])
	if _, err := observed(scene, 1, 1); err == nil || !strings.Contains(err.Error(), "occupied") {
		t.Fatal(err)
	}
}
