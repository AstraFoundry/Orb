package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Use the same in-memory desktop as the layered drawing tests, allowing
// an explicit clear through the real DisplayBoard as well.
type lineGridHost struct {
	*layerHost
	clears int
}

func (h *lineGridHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if step, ok := arg.(protocol.ComputerStep); ok && name == protocol.ActionComputer && step.Op == protocol.DisplayClear {
		h.clears++
		return json.Marshal(h.board.Step(ctx, step))
	}
	return h.layerHost.Action(ctx, name, arg)
}

func TestLineGridAfterClear(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		choices := []string{
			`{"mode":"ink","drawing":{"edit":"add_separate","grid":{"rows":8,"columns":8,"first":"white","alternate":"black"},"caption":"Chessboard."}}`,
			`{"mode":"clear"}`,
			`{"mode":"ink","drawing":{"edit":"add_separate","grid":{"lines":true,"rows":19,"columns":19,"first":"yellow","alternate":"black","dot_inset":4},"caption":"Board."}}`,
		}
		model := staticModel(func(_ context.Context, req llm.Request) (string, error) {
			if len(req.Tools) == 0 && len(choices) == 1 {
				return "Cleared.", nil
			}
			if len(req.Tools) != 1 {
				return "", fmt.Errorf("unexpected model request with %d tools", len(req.Tools))
			}
			switch req.Tools[0].Name {
			case "review_readback", "review_draft":
				return `{"decision":"release"}`, nil
			case "select_context":
				if len(choices) > 0 {
					choice := choices[0]
					choices = choices[1:]
					return choice, nil
				}
			}
			return "", fmt.Errorf("unexpected model request for %s", req.Tools[0].Name)
		})
		h := &lineGridHost{layerHost: newLayerHost()}
		ear := &fakes.Hearing{}
		p := cascade.NewCustom(model, ear, &fakes.Speech{})
		defer p.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		tool := computerSteps(h)
		rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{Language: "en"}, nil, realtime.RuntimeOptions{
			Profile:       realtime.Profile{Screen: "on-demand", Language: "en"},
			OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer rt.Close()
		for i, request := range []string{"Draw a chessboard.", "Clear everything.", "Draw a standard Go board."} {
			before, _ := h.snapshot()
			ear.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: request})
		turn:
			for {
				select {
				case <-ctx.Done():
					t.Fatal(request, ctx.Err())
				case ev, ok := <-rt.Events():
					if !ok || ev.Kind == realtime.Error || ev.Interrupted {
						t.Fatalf("%s failed at %s", request, ev.FailureStage)
					}
					if ev.Kind == realtime.ResponseDone {
						if err := rt.PlaybackStarted(ev.ResponseID); err != nil {
							t.Fatal(err)
						}
						if err := rt.PlaybackCompleted(ev.ResponseID); err != nil {
							t.Fatal(err)
						}
						break turn
					}
				}
			}
			// Let asynchronous cleanup run. After the redraw, also advance
			// the virtual clock past the two-second discard timeout.
			if i == 2 {
				time.Sleep(5 * time.Second)
			}
			synctest.Wait()
			frames, begins := h.snapshot()
			if len(frames) == len(before) || len(begins) != i+1 || h.clears != min(i, 1) {
				t.Fatalf("%s got %d new frames, %d total leases and %d clears", request, len(frames)-len(before), len(begins), h.clears)
			}
			for _, scene := range frames[len(before):] {
				if (scene.Preview == nil && len(scene.Marks) == 0) != (i == 1) {
					t.Fatalf("unexpected blank or stale frame during %s", request)
				}
			}
			scene := frames[len(frames)-1]
			if scene.Preview != nil || len(scene.Marks) != []int{1, 0, 1}[i] {
				t.Fatalf("%s did not settle, preview=%t marks=%d", request, scene.Preview != nil, len(scene.Marks))
			}
			switch i {
			case 0:
				if _, err := openingGrid(openingPaths(scene.Marks[0])); err != nil {
					t.Fatalf("initial chessboard: %v", err)
				}
			case 2:
				checkGoBoard(t, openingPaths(scene.Marks[0]))
			}
		}
	})
}

// Check the projected 1600×1000 paint, independently of the selector and receipt.
func checkGoBoard(t *testing.T, paths []openingPath) {
	t.Helper()
	var xs, ys []int
	var dots int
	for _, p := range paths {
		if p.color != "black" {
			continue
		}
		a, b := p.points[0], p.points[len(p.points)-1]
		switch {
		case p.fill:
			dots++
		case a.X == b.X:
			xs = append(xs, a.X)
		case a.Y == b.Y:
			ys = append(ys, a.Y)
		}
	}
	slices.Sort(xs)
	slices.Sort(ys)
	if len(xs) != 19 || len(ys) != 19 || dots != 9 {
		t.Fatalf("got %d vertical and %d horizontal lines with %d star points", len(xs), len(ys), dots)
	}
	for i, x := range xs {
		for j, y := range ys {
			if openingColor(paths, float64(x), float64(y)) != "black" {
				t.Fatalf("missing line intersection %d,%d", i+1, j+1)
			}
			if i < 18 && j < 18 && openingColor(paths, float64(x+xs[i+1])/2, float64(y+ys[j+1])/2) != "yellow" {
				t.Fatalf("obscured board interior %d,%d", i+1, j+1)
			}
			// A point three pixels off both lines is inside a star and
			// outside the pen width of an ordinary crossing.
			wantStar := i%6 == 3 && j%6 == 3
			if (openingColor(paths, float64(x+3), float64(y+3)) == "black") != wantStar {
				t.Fatalf("wrong star point coverage at %d,%d", i+1, j+1)
			}
		}
	}
}
