package runtime

import (
	"context"
	"fmt"
	"image"
	"math"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// The grader uses the actual painted grid. It shares neither an address
// transform nor the set of changed cells with the model or the renderer.
func (p *paintedPosition) square(name string, rotated bool) *paintedSymbol {
	row, col := int('8'-name[1]), int(name[0]-'a')
	if rotated {
		row, col = 7-row, 7-col
	}
	return &p[row][col]
}

// A move can rescale a symbol by one pixel when rounded cell boundaries
// differ. Every unchanged object must retain its exact box and style.
func checkObjectChange(before, after paintedPosition, rotated bool, edit string) error {
	want := before
	switch edit {
	case "move":
		src, dest := want.square("e2", rotated), want.square("e4", rotated)
		got := after.square("e4", rotated)
		if src.glyph != '♙' || dest.glyph != 0 || got.glyph != src.glyph || got.color != src.color {
			return fmt.Errorf("expected the white pawn from e2 on e4, got %U", got.glyph)
		}
		if dx, dy := got.bounds.Dx()-src.bounds.Dx(), got.bounds.Dy()-src.bounds.Dy(); dx < -2 || dx > 2 || dy < -2 || dy > 2 {
			return fmt.Errorf("unexpected change in pawn size")
		}
		*src, *dest = paintedSymbol{}, *got
	case "replace":
		want.square("b1", rotated).glyph = '♕'
	case "recolor":
		want.square("e1", rotated).color = "red"
	default:
		return fmt.Errorf("unknown test edit %q", edit)
	}
	for row := range want {
		for col, symbol := range want[row] {
			if got := after[row][col]; got != symbol {
				return fmt.Errorf("painted row %d column %d got %+v, want %+v", row+1, col+1, got, symbol)
			}
		}
	}
	return nil
}

func TestLiveObjectEdits(t *testing.T) {
	model := liveLayerModel(t)
	const (
		short = "画棋子。"
		full  = "在这个棋盘上摆上双方开局的棋子。"
	)
	requests := map[string]string{
		"move":    "把白方 e2 的兵移到 e4，其他都不动。",
		"replace": "把白方 b1 的马换成白后，其他棋子和棋盘保持不变。",
		"recolor": "只把白方的王改成红色，其他保持不变。",
	}
	for _, tc := range []struct {
		name, setup string
		edits       []string
	}{
		{"move", short, []string{"move"}},
		{"replace", full, []string{"replace"}},
		{"recolor", full, []string{"recolor"}},
		{"sequence", short, []string{"move", "replace", "recolor"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turns := []string{"画一个国际象棋棋盘。", tc.setup}
			for _, edit := range tc.edits {
				turns = append(turns, requests[edit])
			}
			run := runLayeredInk(t, model, turns...)
			opening := run.commits[1]
			if err := checkOpening(opening); err != nil {
				t.Fatal(err)
			}
			grid, err := openingGrid(openingPaths(opening.Marks[0]))
			if err != nil {
				t.Fatal(err)
			}
			var before paintedPosition
			var rotated bool
			for i, scene := range run.commits[1:] {
				paths := openingPaths(scene.Marks[1])
				if len(paths) != 32 {
					t.Fatalf("turn %d got %d painted objects, want 32", i+2, len(paths))
				}
				for _, path := range paths {
					if path.points[0].Glyph == "" {
						t.Fatal("missing symbol identity")
					}
				}
				got, err := readPaintedSymbols(grid, paths)
				if err != nil {
					t.Fatal(err)
				}
				if i == 0 {
					rotated = got[0][0].glyph == '♖'
				} else if err := checkObjectChange(before, got, rotated, tc.edits[i-1]); err != nil {
					t.Fatalf("%s: %v", tc.edits[i-1], err)
				}
				before = got
			}
			checkObjectFrames(t, run)
		})
	}
}

// Compare independently observed trajectories, including both corners of
// each glyph box. Infer progress from the largest displacement. Tolerate
// integer rounding on moving points, never on stationary siblings.
func objectFrameProgress(a, b, frame ink.Stroke) (float64, bool) {
	if len(a.Points) != len(b.Points) || len(a.Points) != len(frame.Points) {
		return 0, false
	}
	want := a
	want.Points = slices.Clone(a.Points)
	var span int
	var progress float64
	for i, p := range a.Points {
		target, shown := b.Points[i], frame.Points[i]
		for _, v := range [][3]int{{p.X, target.X, shown.X}, {p.Y, target.Y, shown.Y}} {
			delta := v[1] - v[0]
			if delta == 0 && v[2] != v[0] || v[2] < min(v[0], v[1]) || v[2] > max(v[0], v[1]) {
				return 0, false
			}
			if abs := max(delta, -delta); abs > span {
				span = abs
				progress = float64(v[2]-v[0]) / float64(delta)
			}
		}
		want.Points[i].X, want.Points[i].Y = target.X, target.Y
	}
	if span < 2 || !sameMark(want, b) {
		return 0, false
	}
	for i, p := range a.Points {
		target, shown := b.Points[i], frame.Points[i]
		if math.Abs(float64(shown.X-p.X)-progress*float64(target.X-p.X)) > 1 ||
			math.Abs(float64(shown.Y-p.Y)-progress*float64(target.Y-p.Y)) > 1 {
			return 0, false
		}
		want.Points[i].X, want.Points[i].Y = shown.X, shown.Y
	}
	return progress, sameMark(want, frame)
}

// Initial additions can reveal their geometry in pieces. Replacements
// must either move intact objects continuously or switch atomically.
func checkObjectFrames(t *testing.T, run layerRun) {
	t.Helper()
	step := 0
	var previous float64
	for i, frame := range run.paints {
		if step == 0 && (frame.Preview != nil || len(frame.Marks) != 2) {
			continue
		}
		if frame.Preview != nil || len(frame.Marks) != 2 || !sameMark(frame.Marks[0], run.commits[0].Marks[0]) {
			t.Fatalf("frame %d exposed a partial replacement", i)
		}
		objects := frame.Marks[1]
		if step > 0 && sameMark(objects, run.commits[step].Marks[1]) && previous == 0 {
			continue
		}
		if step+1 >= len(run.commits) {
			t.Fatalf("unexpected frame %d after final commit", i)
		}
		target := run.commits[step+1].Marks[1]
		if step > 0 {
			start := run.commits[step].Marks[1]
			if _, moving := objectFrameProgress(start, target, target); moving {
				progress, ok := objectFrameProgress(start, target, objects)
				if !ok || progress < previous {
					t.Fatalf("frame %d lost object continuity", i)
				}
				if progress < 1 || !sameMark(objects, target) {
					previous = progress
					continue
				}
				if previous == 0 {
					t.Fatalf("frame %d jumped to the destination without intermediate motion", i)
				}
			}
		}
		if !sameMark(objects, target) {
			t.Fatalf("frame %d changed objects outside a committed edit", i)
		}
		step++
		previous = 0
	}
	if step != len(run.commits)-1 {
		t.Fatal("missing visible object change")
	}
}

func TestLiveObjectRelation(t *testing.T) {
	runObjectRelation(t, liveLayerModel(t), false)
}

func TestLiveObjectInterruption(t *testing.T) {
	runObjectRelation(t, liveLayerModel(t), true)
}

// Withhold one completed proposal until the runtime cancels it, then
// deliver the late result. A canceled removal must not change the
// catalog used by the immediately following movement.
type heldEdit struct {
	llm.Model
	held    atomic.Bool
	pending chan struct{}
}

func (m *heldEdit) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	stream, err := m.Model.Stream(ctx, req)
	if err != nil || len(req.Tools) != 1 || req.Tools[0].Name != "edit_object" || m.held.Swap(true) {
		return stream, err
	}
	var reply []llm.Delta
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case d, ok := <-stream:
			if !ok {
				return nil, fmt.Errorf("missing held edit")
			}
			if d.Err != nil {
				return nil, d.Err
			}
			reply = append(reply, d)
			if d.Done {
				close(m.pending)
				<-ctx.Done()
				out := make(chan llm.Delta, len(reply))
				for _, item := range reply {
					out <- item
				}
				close(out)
				return out, nil
			}
		}
	}
}

func runObjectRelation(t *testing.T, model llm.Model, interrupt bool) {
	t.Helper()
	var interruption *layerInterruption
	if interrupt {
		held := &heldEdit{Model: model, pending: make(chan struct{})}
		model = held
		interruption = &layerInterruption{before: 2, request: "Delete the red star.", pending: held.pending}
	}
	run := runLayeredTurns(t, model, interruption,
		"Draw an empty rectangular grid of 5 columns and 3 rows of alternating gray and mint tiles. No labels or decorations.",
		"On this grid place a red ★ in the top left cell and a blue ♥ in the bottom right cell. Leave all other cells blank.",
		"Move just the star to the cell immediately to the left of the heart.",
		"Make that star green. Keep its position.",
		"Remove only the heart.")
	checkObjectFrames(t, run)
	grid, err := paintedGrid(openingPaths(run.commits[0].Marks[0]), 5, 3)
	if err != nil {
		t.Fatal(err)
	}
	var heart, star paintedSymbol
	for i, scene := range run.commits[1:] {
		paths := openingPaths(scene.Marks[1])
		got, err := readPaintedSymbols(grid, paths)
		if err != nil {
			t.Fatal(err)
		}
		var want paintedPosition
		count := 2
		if i == 0 {
			star, heart = got[0][0], got[2][4]
			if star.glyph != '★' || star.color != "red" || heart.glyph != '♥' || heart.color != "blue" {
				t.Fatal("wrong symbols, colors or starting cells")
			}
			want[0][0] = star
		} else {
			if i == 1 {
				star.bounds = got[2][3].bounds
			}
			if i == 2 {
				star.color = "green"
			}
			want[2][3] = star
		}
		if i < 3 {
			want[2][4] = heart
		} else {
			count = 1
		}
		if len(paths) != count || got != want {
			t.Fatalf("turn %d changed object count, location, style or identity", i+2)
		}
	}
}

func TestObjectEditGrader(t *testing.T) {
	var start paintedPosition
	pawn := paintedSymbol{'♙', "white", image.Rect(0, 0, 80, 80)}
	start[6][3], start[6][4] = pawn, pawn
	start[7][4] = paintedSymbol{'♔', "white", image.Rect(0, 0, 80, 80)}
	correct := start
	correct[6][4], correct[4][4] = paintedSymbol{}, pawn
	if err := checkObjectChange(start, correct, false, "move"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		src, dest string
	}{
		{"e2-to-e5", "e2", "e5"},
		{"d2-to-e5", "d2", "e5"},
		{"wrong-source", "d2", "e4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := start
			*got.square(tc.src, false), *got.square(tc.dest, false) = paintedSymbol{}, pawn
			if checkObjectChange(start, got, false, "move") == nil {
				t.Fatal("accepted wrong move")
			}
		})
	}
	red := start
	red[7][4].color = "red"
	if err := checkObjectChange(start, red, false, "recolor"); err != nil {
		t.Fatal(err)
	}
	red[6][4].bounds.Min.X++
	if checkObjectChange(start, red, false, "recolor") == nil {
		t.Fatal("accepted a change to an unrelated object")
	}
}

// Two model geometry calls populate the canvas. No further geometry
// generation is permitted, even when a patch changes a symbol's row.
type relationScript struct {
	index     int
	interrupt bool
}

func (m *relationScript) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if out := fixtureDecision(req, ""); out != nil {
		return out, nil
	}
	const edit = `{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"design":"revise one symbol","caption":"Updated."}}`
	type call struct{ tool, arguments string }
	script := []call{
		{"select_context", `{"mode":"ink","drawing":{"edit":"add_separate","color":"multicolor","design":"tiled grid","caption":"Grid."}}`},
		{realtime.AnnotateScreen, `{"strokes":[{"color":"gray","fill":true,"path":"M 100 260 L 900 260 L 900 740 L 100 740 Z","tiles":{"rows":3,"columns":5,"alternate":"mint"}}]}`},
		{"select_context", `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"symbol_count":2,"color":"multicolor","design":"star and heart","caption":"Shapes."}}`},
		{realtime.AnnotateScreen, `{"strokes":[{"row":1,"symbols":"★    ","color":"red"},{"row":3,"symbols":"    ♥","color":"blue"}]}`},
		{"select_context", edit}, {"edit_object", `{"id":1,"relation":"left","to_id":2}`},
		{"select_context", edit}, {"edit_object", `{"id":1,"color":"green"}`},
		{"select_context", edit}, {"edit_object", `{"id":2,"delete":true}`},
	}
	if m.interrupt {
		script = slices.Insert(script, 4, call{"select_context", edit}, call{"edit_object", `{"id":1,"delete":true}`})
	}
	if m.index >= len(script) || len(req.Tools) != 1 || req.Tools[0].Name != script[m.index].tool {
		return nil, fmt.Errorf("unexpected object edit request at step %d", m.index)
	}
	action := script[m.index]
	m.index++
	out := make(chan llm.Delta, 1)
	out <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{ID: "draw", Name: action.tool, Arguments: action.arguments}}}
	close(out)
	return out, nil
}

func TestObjectRelation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { runObjectRelation(t, &relationScript{}, false) })
}

func TestObjectInterruption(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { runObjectRelation(t, &relationScript{interrupt: true}, true) })
}
