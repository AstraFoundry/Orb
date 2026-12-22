package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Real DisplayBoard and lease checks with only a memory paint sink. No
// desktop pixels, control operations or user history enter the model.
type layerHost struct {
	board  computer.DisplayBoard
	mu     sync.Mutex
	paints []ink.Scene
	begins []protocol.ComputerStep
}

// Preview rollback may paint after the response reports a failure. Record
// immutable scenes under the same lock used to take grading snapshots.
// Never hold the lock across a board action or a blocked paint callback.
func (h *layerHost) record(scene ink.Scene) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.paints = append(h.paints, scene)
}

func (h *layerHost) snapshot() ([]ink.Scene, []protocol.ComputerStep) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.paints), slices.Clone(h.begins)
}

func (h *layerHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if name == protocol.ActionDiscardInk {
		h.board.Discard(arg.(protocol.WindowPreview).Frame)
		return nil, nil
	}
	step, ok := arg.(protocol.ComputerStep)
	if name != protocol.ActionComputer || !ok || step.Op != protocol.DisplayBegin && step.Op != protocol.DisplayInk {
		return nil, fmt.Errorf("unexpected host action %s", name)
	}
	if step.Op == protocol.DisplayBegin {
		h.mu.Lock()
		h.begins = append(h.begins, step)
		h.mu.Unlock()
	}
	return json.Marshal(h.board.Step(ctx, step))
}

type layerRun struct {
	paints  []ink.Scene
	commits []ink.Scene
}

func newLayerHost() *layerHost {
	h := new(layerHost)
	h.board.Current = func(context.Context) (computer.Display, error) { return computer.Display{ID: 1, W: 1600, H: 1000}, nil }
	h.board.Revision = func() uint64 { return 1 }
	h.board.Paint = func(_ context.Context, _ computer.Display, scene ink.Scene, _ uint64) error {
		h.record(scene)
		return nil
	}
	return h
}

func TestLayerHostAsyncRollback(t *testing.T) {
	h := newLayerHost()
	frame := h.board.Step(t.Context(), protocol.ComputerStep{Op: protocol.DisplayBegin}).Frame
	step := protocol.ComputerStep{Op: protocol.DisplayInk, Frame: frame, Ink: &ink.Update{Phase: "begin", ID: "partial", Tool: "pen", Path: "400,400"}}
	if result := h.board.Step(t.Context(), step); result.Status != "ink_begin" {
		t.Fatal(result)
	}
	done := make(chan struct{})
	go func() { defer close(done); h.board.Discard(frame) }()
	// A failure can be observed before or after the asynchronous discard.
	atError, _ := h.snapshot()
	<-done
	after, _ := h.snapshot()
	if len(atError) < 1 || len(atError) > 2 || atError[0].Preview == nil || len(after) != 2 || after[1].Preview != nil || len(after[1].Marks) != 0 {
		t.Fatal("rollback changed the failure snapshot or retained the partial mark")
	}
}

type layerInterruption struct {
	before  int
	request string
	pending <-chan struct{}
}

func runLayeredInk(t *testing.T, model llm.Model, requests ...string) layerRun {
	t.Helper()
	return runLayeredTurns(t, model, nil, requests...)
}

func runLayeredTurns(t *testing.T, model llm.Model, interruption *layerInterruption, requests ...string) layerRun {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
	defer cancel()
	h := newLayerHost()
	p := cascade.NewCustom(model, &fakes.Hearing{}, &fakes.Speech{})
	defer p.Close()
	p.TraceScope = func(_ string, mode string, resumed, _ bool) {
		t.Logf("mode=%s resumed=%v", mode, resumed)
	}
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: true, Language: "zh-Hans"}, nil, realtime.RuntimeOptions{Profile: realtime.Profile{Screen: "on-demand", Language: "zh-Hans"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)}})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	var run layerRun
	var first ink.Stroke
	var overlay string
	for i, request := range requests {
		before := len(run.paints)
		_, sessions := h.snapshot()
		var reply strings.Builder
		var clarification bool
		correcting := interruption != nil && i == interruption.before
		if correcting {
			if err := rt.SendText(interruption.request); err != nil {
				t.Fatal(err)
			}
		wait:
			for {
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-interruption.pending:
					break wait
				case ev, ok := <-rt.Events():
					if !ok || ev.Kind == realtime.ResponseDone || ev.Kind == realtime.Error {
						t.Fatalf("turn %d finished without an interruptible proposal", i)
					}
				}
			}
			t.Logf("interrupting turn %d before dispatch", i)
		}
		if err := rt.SendText(request); err != nil {
			t.Fatal(err)
		}
	turn:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-rt.Events():
				if correcting && ev.Interrupted && (ev.Kind == realtime.PlaybackFlush || ev.Kind == realtime.ResponseDone) {
					continue
				}
				if !ok || ev.Kind == realtime.Error || ev.Interrupted {
					frames, _ := h.snapshot()
					t.Fatalf("turn %d failed at %s after %d paints", i, ev.FailureStage, len(frames)-before)
				}
				if ev.Kind == realtime.ResponseText {
					reply.WriteString(ev.Text)
				}
				if ev.Kind == realtime.ResponseDone {
					clarification = ev.AwaitingClarification
					break turn
				}
			}
		}
		frames, begins := h.snapshot()
		run.paints = frames
		if len(frames) == before {
			// Synthetic fixture only. Preserve evidence of a clarification
			// or a claim of success without using the reply as the oracle.
			t.Fatalf("turn %d had no paint, canvas requests=%d clarification=%t reply=%.120q", i, len(begins)-len(sessions), clarification, reply.String())
		}
		scene := frames[len(frames)-1]
		if scene.Preview != nil || len(scene.Marks) != min(i+1, 2) {
			t.Fatalf("turn %d unexpected committed layer count, got %d", i, len(scene.Marks))
		}
		if i == 0 {
			first = scene.Marks[0]
		} else {
			for _, frame := range frames[before:] {
				if len(frame.Marks) == 0 || !slices.Equal(first.Points, frame.Marks[0].Points) || first.Square != frame.Marks[0].Square || first.Color != frame.Marks[0].Color || first.Width != frame.Marks[0].Width || first.Tool != frame.Marks[0].Tool {
					t.Fatal("existing drawing changed during addition")
				}
			}
			if scene.Marks[1].Square != first.Square || len(begins) != i+1 || first.ID == "" {
				t.Fatal("addition lost the original layer or grid")
			}
			if i == 1 && begins[i].PriorInk != first.ID || i > 1 && (begins[i].PriorInk != "" || scene.Marks[1].ID == overlay) {
				t.Fatal("wrong addition or revision target")
			}
			overlay = scene.Marks[1].ID
		}
		run.commits = append(run.commits, scene)
		t.Logf("turn=%d paints=%d points=%d", i, len(frames)-before, len(scene.Marks[len(scene.Marks)-1].Points))
	}
	return run
}

func TestLiveLayeredInk(t *testing.T) {
	model := liveLayerModel(t)
	t.Run("opening", func(t *testing.T) {
		h := runLayeredInk(t, model, "画一张国际象棋的棋盘。", "在这个棋盘上摆上双方开局的棋子。")
		gradeOpening(t, h.commits[1])
		if h.paints[len(h.paints)-1].Marks[1].Points[0].Glyph == "" {
			t.Fatal("piece identities could not be verified from freehand outlines")
		}
	})
	t.Run("off_center", func(t *testing.T) {
		h := runLayeredInk(t, model, "Draw a single blue rectangular outline on the left side of my desktop.", "Put a small red dot right in its center. Keep the original outline.", "Change just that dot to green. Keep its exact size and position.")
		marks := h.paints[len(h.paints)-1].Marks
		bounds := func(m ink.Stroke) (int, int, int, int) {
			x0, y0, x1, y1 := 1000, 1000, 0, 0
			for _, p := range m.Points {
				x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
			}
			return (x0 + x1) / 2, (y0 + y1) / 2, x1 - x0, y1 - y0
		}
		x, y, w, height := bounds(marks[0])
		cx, cy, dw, dh := bounds(marks[1])
		var original ink.Stroke
		for _, frame := range h.paints {
			if len(frame.Marks) == 2 {
				original = frame.Marks[1]
				break
			}
		}
		if len(original.Points) == 0 || original.Points[0].Color != "red" || !slices.EqualFunc(original.Points, marks[1].Points, func(a, b ink.Point) bool { a.Color, b.Color = "", ""; return a == b }) {
			t.Fatal("recolor changed the dot geometry or lost the original color")
		}
		if x >= 450 || w < 50 || height < 50 || dw*2 >= w || dh*2 >= height || max(x-cx, cx-x) > w/10 || max(y-cy, cy-y) > height/10 || marks[1].Points[0].Color != "green" {
			t.Fatalf("base center (%d,%d) span (%d,%d), addition center (%d,%d) span (%d,%d)", x, y, w, height, cx, cy, dw, dh)
		}
	})
}
