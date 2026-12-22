package runtime

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Run the live selector and drawing model on a disposable, non-square display.
// Grade the projected ink and the veto independently of successful receipts.
func TestLiveRetainedDrawing(t *testing.T) {
	model := liveLayerModel(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	h := &inkCommandHost{layerHost: newLayerHost()}
	p := cascade.NewCustom(model, &fakes.Hearing{}, &fakes.Speech{})
	defer p.Close()
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: true, Language: "en"}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Language: "en", Screen: "on-demand"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	var original ink.Stroke
	for i, request := range []string{
		"Put one solid purple disk in the middle of my screen.",
		"Keep it exactly where it is and switch just its color to orange.",
		"Leave the drawing untouched. Which color did you use last? Reply with only the color.",
	} {
		before, _ := h.snapshot()
		h.mu.Lock()
		count := len(h.ops)
		h.mu.Unlock()
		if err := rt.SendText(request); err != nil {
			t.Fatal(err)
		}
		var answer strings.Builder
	turn:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-rt.Events():
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					t.Fatalf("turn %d failed at %s", i+1, ev.FailureStage)
				}
				if ev.Kind == realtime.ResponseText {
					answer.WriteString(ev.Text)
				}
				if ev.Kind == realtime.ResponseDone {
					break turn
				}
			}
		}
		frames, _ := h.snapshot()
		if i == 2 {
			h.mu.Lock()
			ops := slices.Clone(h.ops[count:])
			h.mu.Unlock()
			if len(ops) != 0 || len(frames) != len(before) {
				t.Fatalf("question changed the display or invoked the host, operations %v", ops)
			}
			if !strings.EqualFold(strings.Trim(strings.TrimSpace(answer.String()), ".!"), "orange") {
				t.Fatal("wrong color recalled")
			}
			continue
		}
		if len(frames) == len(before) {
			t.Fatalf("turn %d made no mark", i+1)
		}
		for _, frame := range frames[len(before):] {
			if frame.Preview == nil && len(frame.Marks) == 0 {
				t.Fatalf("turn %d exposed a blank frame", i+1)
			}
		}
		scene := frames[len(frames)-1]
		if scene.Preview != nil || len(scene.Marks) != 1 {
			t.Fatalf("turn %d did not settle to one mark", i+1)
		}
		mark := scene.Marks[0]
		if i == 0 {
			checkCenteredDisk(t, mark, "purple")
			original = mark
			continue
		}
		checkCenteredDisk(t, mark, "orange")
		if original.Square != mark.Square || original.Width != mark.Width || original.Tool != mark.Tool ||
			!slices.EqualFunc(original.Points, mark.Points, func(a, b ink.Point) bool {
				a.Color, b.Color = "", ""
				return a == b
			}) {
			t.Fatal("color edit changed the drawing geometry or brush")
		}
	}
}

// Sample the filled interior and the space immediately outside the disk
// in display coordinates. A closed loop, ellipse or filled box is insufficient.
func checkCenteredDisk(t *testing.T, mark ink.Stroke, want string) {
	t.Helper()
	paths := openingPaths(mark)
	if len(paths) == 0 || openingColor(paths, 800, 500) != want {
		t.Fatalf("missing %s fill at the center", want)
	}
	var radius float64
	for _, path := range paths {
		for _, p := range path.points {
			radius = max(radius, math.Hypot(float64(p.X-800), float64(p.Y-500)))
		}
	}
	if radius < 2 {
		t.Fatal("disk has no visible extent")
	}
	for i := range 32 {
		dy, dx := math.Sincos(float64(i) * math.Pi / 16)
		at := func(r float64) string { return openingColor(paths, 800+r*dx, 500+r*dy) }
		if at(radius*0.5) != want || at(radius*0.90) != want || at(radius*1.1) != "" {
			t.Fatalf("wrong %s disk coverage at sample %d, radius %.1f", want, i, radius)
		}
	}
}
