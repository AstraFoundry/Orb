package runtime

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Use an isolated host and the production selector, planner, verifier and
// playback code. The grader observes painted frames and actual host actions.
// A successful reply or matching receipt alone cannot pass any edit.
func styleTurns(t *testing.T, language string) func(string, int) []ink.Stroke {
	t.Helper()
	model := liveLayerModel(t)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	t.Cleanup(cancel)
	h := &inkCommandHost{layerHost: newLayerHost()}
	p := cascade.NewCustom(model, &fakes.Hearing{}, &fakes.Speech{})
	t.Cleanup(p.Close)
	p.TraceScope = func(_ string, mode string, _, _ bool) { t.Logf("scope=%s", mode) }
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: true, Language: language}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Language: language, Screen: "on-demand"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	index := 0
	return func(words string, layers int) []ink.Stroke {
		t.Helper()
		index++
		before, _ := h.snapshot()
		h.mu.Lock()
		count := len(h.ops)
		h.mu.Unlock()
		if err := rt.SendText(words); err != nil {
			t.Fatal(err)
		}
		var reply strings.Builder
	turn:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-rt.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatalf("turn %d failed at %s", index, ev.FailureStage)
				}
				if ev.Kind == realtime.ResponseText {
					reply.WriteString(ev.Text)
				}
				if ev.Kind == realtime.ResponseDone {
					break turn
				}
			}
		}
		all, _ := h.snapshot()
		frames := all[len(before):]
		h.mu.Lock()
		ops := slices.Clone(h.ops[count:])
		h.mu.Unlock()
		answer := strings.TrimSpace(reply.String())
		t.Logf("turn=%d frames=%d operations=%d reply=%.120q", index, len(frames), len(ops), answer)
		if answer == "" {
			t.Fatalf("turn %d was silent", index)
		}
		if layers == 0 {
			if len(ops) != 0 || len(frames) != 0 {
				t.Fatalf("aside on turn %d affected the host", index)
			}
			return nil
		}
		if len(frames) == 0 {
			t.Fatalf("turn %d did not paint", index)
		}
		scene := frames[len(frames)-1]
		if scene.Preview != nil || len(scene.Marks) != layers || !slices.Contains(ops, "ready") {
			t.Fatalf("turn %d did not settle to %d layers", index, layers)
		}
		// Every replacement must be atomic. An append may animate but
		// cannot hide or repaint an earlier layer, even briefly.
		if len(before) != 0 {
			prev := before[len(before)-1].Marks
			if layers == len(prev) && (len(frames) != 1 || !slices.Equal(ops, []string{protocol.DisplayBegin, "ready"})) {
				t.Fatalf("turn %d did not replace atomically, operations %v", index, ops)
			}
			if layers > len(prev) {
				for _, frame := range frames {
					if len(frame.Marks) < len(prev) || !slices.EqualFunc(frame.Marks[:len(prev)], prev, sameMark) {
						t.Fatal("append changed existing artwork")
					}
				}
			}
		}
		return scene.Marks
	}
}

// Compare effective colors in the projection. This also catches a lost
// background fill, a different brush, or a path that moved by one unit.
func checkStyleChange(t *testing.T, before, after ink.Stroke, changes map[string]string) {
	t.Helper()
	a, b := openingPaths(before), openingPaths(after)
	if before.Tool != after.Tool || before.Square != after.Square || before.Text != after.Text || before.Width != after.Width || len(a) != len(b) {
		t.Fatal("style edit changed the projection, brush or path count")
	}
	seen := make(map[string]bool)
	for i, path := range a {
		want, ok := changes[path.color]
		if !ok {
			want = path.color
		} else {
			seen[path.color] = true
		}
		if b[i].color != want || !slices.EqualFunc(path.points, b[i].points, func(p, q ink.Point) bool {
			p.Color, q.Color = "", ""
			return p == q
		}) {
			t.Fatalf("path %d moved or changed style incorrectly, got %s want %s", i, b[i].color, want)
		}
	}
	if len(seen) != len(changes) {
		t.Fatal("the original drawing lacked a requested source color")
	}
}

func styleGrid(t *testing.T, mark ink.Stroke, cols, rows int) [2]string {
	t.Helper()
	paths := openingPaths(mark)
	grid, err := paintedGrid(paths, cols, rows)
	if err != nil {
		t.Fatal(err)
	}
	var colors [2]string
	for row := range rows {
		for col := range cols {
			i := (row + col) % 2
			x, y := grid[row][col].at(.5, .5)
			got := openingColor(paths, x, y)
			if colors[i] == "" {
				colors[i] = got
			}
			if got == "" || got != colors[i] {
				t.Fatalf("missing or inconsistent color at row %d column %d", row+1, col+1)
			}
		}
	}
	if colors[0] == colors[1] {
		t.Fatal("lost checker pattern")
	}
	t.Logf("grid=%dx%d colors=%v", cols, rows, colors)
	return colors
}

func TestLiveStyleConversation(t *testing.T) {
	for _, variant := range []string{"correction", "direct"} {
		t.Run(variant, func(t *testing.T) {
			turn := styleTurns(t, "zh-Hans")
			first := turn("请在桌面画一个黑白相间的国际象棋棋盘，不放棋子。", 1)[0]
			colors := styleGrid(t, first, 8, 8)
			if !slices.Contains(colors[:], "black") || !slices.Contains(colors[:], "white") {
				t.Fatal("wrong starting palette")
			}
			if variant == "correction" {
				next := turn("嗯，不要用黑色和白色，帮它换一套更舒服的冷色调配色吧。", 1)[0]
				pair := styleGrid(t, next, 8, 8)
				for _, c := range pair {
					if c == "black" || c == "white" || c == "brown" {
						t.Fatal("unexpected color after switching to a cool palette", c)
					}
				}
				checkStyleChange(t, first, next, map[string]string{colors[0]: pair[0], colors[1]: pair[1]})
				first, colors = next, pair
				turn("怎么不说话？", 0)
			}
			brown := turn("你把它改成棕色的。", 1)[0]
			pair := styleGrid(t, brown, 8, 8)
			if !slices.Contains(pair[:], "brown") {
				t.Fatal("brown was not applied")
			}
			checkStyleChange(t, first, brown, map[string]string{colors[0]: pair[0], colors[1]: pair[1]})
			if variant == "correction" {
				request, target := "所有棕色的格子全部换成紫色，另一种颜色不要动。", "purple"
				if slices.Contains(pair[:], target) {
					request, target = "所有棕色的格子全部换成红色，另一种颜色不要动。", "red"
				}
				last := turn(request, 1)[0]
				checkStyleChange(t, brown, last, map[string]string{"brown": target})
				styleGrid(t, last, 8, 8)
			}
		})
	}
}

func TestLiveStyleChild(t *testing.T) {
	turn := styleTurns(t, "en")
	base := turn("Draw a rectangular tiled panel four columns wide and three rows tall in alternating orange and gray.", 1)[0]
	grid := styleGrid(t, base, 4, 3)
	if !slices.Contains(grid[:], "orange") || !slices.Contains(grid[:], "gray") {
		t.Fatal("wrong starting colors")
	}
	original := turn("Add one solid blue disk centered in the top left tile.", 2)
	revised := turn("Replace all the orange on the panel with mint. Leave the gray and the disk alone.", 2)
	checkStyleChange(t, base, revised[0], map[string]string{"orange": "mint"})
	if !sameMark(original[1], revised[1]) {
		t.Fatal("restyling the base changed its child")
	}
	last := turn("Move the disk two columns to the right, keeping the panel intact.", 2)
	if !sameMark(revised[0], last[0]) {
		t.Fatal("moving the child changed the revised panel")
	}
	cells, err := paintedGrid(openingPaths(base), 4, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i, mark := range []ink.Stroke{original[1], last[1]} {
		paths := openingPaths(mark)
		for row := range 3 {
			for col := range 4 {
				x, y := cells[row][col].at(.5, .5)
				want := ""
				if row == 0 && col == i*2 {
					want = "blue"
				}
				if openingColor(paths, x, y) != want {
					t.Fatalf("incorrect marker placement on frame %d at %d,%d", i, col, row)
				}
			}
		}
	}
}

func TestLiveStyleIllustrations(t *testing.T) {
	for _, tc := range []struct {
		name, request, edit string
		colors              []string
		changes             map[string]string
	}{
		{"stripes", "On my desktop draw a simple horizontal flag with three solid horizontal stripes. From top to bottom they are red, yellow and blue. No pole, outline or decoration.", "Swap the red and blue colors. Keep the yellow stripe and all the shapes exactly as they are.", []string{"red", "yellow", "blue"}, map[string]string{"red": "blue", "blue": "red"}},
		{"emblem", "Draw a flat two-color emblem centered on screen. A large solid teal disk with a smaller solid orange triangle in its center. Nothing else.", "Turn every teal area purple. Do not move or recolor the orange accent.", []string{"teal", "orange"}, map[string]string{"teal": "purple"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			turn := styleTurns(t, "en")
			first := turn(tc.request, 1)[0]
			// A path hidden by later paint cannot establish a visible color.
			seen := map[string]int{}
			paths := openingPaths(first)
			for y := 5.; y < 1000; y += 10 {
				for x := 5.; x < 1600; x += 10 {
					seen[openingColor(paths, x, y)]++
				}
			}
			for _, color := range tc.colors {
				if seen[color] < 10 {
					t.Fatalf("missing visible %s fill", color)
				}
			}
			revised := turn(tc.edit, 1)[0]
			checkStyleChange(t, first, revised, tc.changes)
		})
	}
}
