package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Two independent drawings. Hold the final provider event for the second one
// until the production display board has painted the provisional geometry.
type inkCommandScript struct {
	color                     string
	stream                    chan llm.Delta
	selectors, drawing, extra int
}

func (m *inkCommandScript) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) != 1 || req.WindowPreview != nil {
		return nil, fmt.Errorf("unexpected model scope")
	}
	out := make(chan llm.Delta, 1)
	defer close(out)
	switch req.Tools[0].Name {
	case "select_context":
		m.selectors++
		color := m.color
		if m.selectors == 1 {
			color = "teal"
		}
		out <- llm.Delta{Done: true, Text: fmt.Sprintf(`{"mode":"ink","drawing":{"edit":"add_separate","color":"%s","width":4,"caption":"Drawn."}}`, color)}
	case realtime.AnnotateScreen:
		m.drawing++
		switch m.drawing {
		case 1:
			out <- inkFinal("anchor", `{"points":["40,40","60,40"]}`)
		case 2:
			return m.stream, nil
		default:
			// Record attempts at recovery without giving the model another drawing.
			m.extra++
			out <- llm.Delta{Done: true}
		}
	default:
		return nil, fmt.Errorf("unexpected model tool %q", req.Tools[0].Name)
	}
	return out, nil
}

func inkFinal(id, args string) llm.Delta {
	d := llm.Delta{Done: true}
	if args != "" {
		d.ToolCalls = []llm.ToolCall{{Name: realtime.AnnotateScreen, ID: id, Arguments: args}}
	}
	return d
}

type inkCommandHost struct {
	*layerHost
	preview chan struct{}
	ops     []string
}

func (h *inkCommandHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	op := name
	if step, ok := arg.(protocol.ComputerStep); ok && name == protocol.ActionComputer {
		op = step.Op
		if op == protocol.DisplayInk && step.Ink != nil {
			op = step.Ink.Phase
		}
	}
	h.mu.Lock()
	h.ops = append(h.ops, op)
	h.mu.Unlock()
	result, err := h.layerHost.Action(ctx, name, arg)
	if op == "begin" {
		select {
		case h.preview <- struct{}{}:
		default:
		}
	}
	return result, err
}

type inkCommandCase struct {
	request, color, prefix, suffix, final string
	changedID, interrupt                  bool
	want                                  []ink.Point // nil means no new layer
}

func TestInkCommandContinuity(t *testing.T) {
	const line = `{"points":["200,500","300,170",`
	const tail = `"400,500","530,260"]}`
	const pennant = `{"strokes":[{"color":"orange","fill":true,"path":"M300 200L560 300L300 400Z"},`
	const pole = `{"color":"gray","fill":false,"path":"M300 200L300 750"}]}`
	peaks := []ink.Point{{X: 200, Y: 500}, {X: 300, Y: 170}, {X: 400, Y: 500}, {X: 530, Y: 260}}
	flag := []ink.Point{{X: 300, Y: 200, Color: "orange", Fill: true}, {X: 560, Y: 300}, {X: 300, Y: 400}, {X: 300, Y: 200}, {X: 300, Y: 200, Move: true, Color: "gray"}, {X: 300, Y: 750}}
	ridge := inkCommandCase{request: "Sketch two mountain peaks.", color: "purple", prefix: line, suffix: tail, final: line + tail, want: peaks}
	banner := inkCommandCase{request: "Draw a flag on a pole.", color: "multicolor", prefix: pennant, suffix: pole, final: pennant + pole, want: flag}
	cases := map[string]inkCommandCase{
		"original_points":   ridge,
		"original_contours": banner,
		"escaped_lift": {
			request: "Draw two separate rain streaks.", color: "blue", prefix: `{"points":["490,120","420,295",`, suffix: `"|","750,600","680,775"]}`,
			final: `{"points":["490\u002c120","420,295","\u007c","750,600","680,775"]}`,
			want:  []ink.Point{{X: 490, Y: 120}, {X: 420, Y: 295}, {X: 750, Y: 600, Move: true}, {X: 680, Y: 775}},
		},
	}
	reformatted := ridge
	reformatted.final = `{ "points" : [ "200,500", "300,170", "400,500", "530,260" ] }`
	cases["whitespace"] = reformatted
	reordered := banner
	reordered.final = `{"strokes":[{"fill":true,"path":"M300 200L560 300L300 400Z","color":"orange"},{"path":"M300 200L300 750","fill":false,"color":"gray"}]}`
	cases["object_key_order"] = reordered
	for _, name := range []string{"changed_prefix", "different_id", "missing_final", "incomplete_stream", "late_after_stop", "duplicate_key"} {
		bad := ridge
		bad.want = nil
		switch name {
		case "changed_prefix":
			bad.final = strings.Replace(bad.final, "300,170", "310,180", 1)
		case "different_id":
			bad.changedID = true
		case "missing_final":
			bad.final = ""
		case "incomplete_stream":
			bad.suffix = ""
		case "late_after_stop":
			bad.interrupt = true
		case "duplicate_key":
			bad.final = `{"points":[],` + bad.final[1:]
		}
		cases[name] = bad
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { synctest.Test(t, func(t *testing.T) { checkInkCommand(t, tc) }) })
	}
}

func checkInkCommand(t *testing.T, tc inkCommandCase) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	h := &inkCommandHost{layerHost: newLayerHost(), preview: make(chan struct{}, 1)}
	m := &inkCommandScript{color: tc.color, stream: make(chan llm.Delta, 3)}
	p := cascade.NewCustom(m, &fakes.Hearing{}, &fakes.Speech{})
	defer p.Close()
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, p, realtime.Config{TextOnly: true, Language: "en"}, nil, realtime.RuntimeOptions{
		Profile:       realtime.Profile{Language: "en", Screen: "on-demand"},
		OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, m, tool)},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	for _, part := range []string{tc.prefix, tc.suffix} {
		if part != "" {
			m.stream <- llm.Delta{ArgumentFragment: &llm.ToolCall{ID: "art", Name: realtime.AnnotateScreen, Arguments: part}}
		}
	}
	start := 0
	for turn, request := range []string{"Draw a short teal line.", tc.request} {
		if err := rt.SendText(request); err != nil {
			t.Fatal(err)
		}
		var preview <-chan struct{}
		if turn == 1 {
			preview = h.preview
		}
	wait:
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-preview:
				preview = nil
				synctest.Wait()
				frames, _ := h.snapshot()
				if len(frames) <= start || frames[len(frames)-1].Preview == nil {
					t.Fatal("no preview before provider completion")
				}
				if tc.interrupt {
					if err := rt.Interrupt(); err != nil {
						t.Fatal(err)
					}
				}
				id := "art"
				if tc.changedID {
					id = "other"
				}
				m.stream <- inkFinal(id, tc.final)
				close(m.stream)
			case ev, ok := <-rt.Events():
				if !ok || ev.Kind == realtime.Error {
					t.Fatalf("turn %d failed at %s", turn, ev.FailureStage)
				}
				if ev.Kind == realtime.PlaybackFlush && turn == 1 && tc.interrupt && ev.Interrupted {
					break wait
				}
				if ev.Kind == realtime.ResponseDone {
					if ev.Interrupted || preview != nil {
						t.Fatal("unexpected early termination")
					}
					break wait
				}
			}
		}
		synctest.Wait()
		if turn == 0 {
			frames, _ := h.snapshot()
			start = len(frames)
			if start == 0 || len(frames[start-1].Marks) != 1 {
				t.Fatal("missing base mark")
			}
		}
	}
	time.Sleep(3 * time.Second)
	synctest.Wait()
	frames, _ := h.snapshot()
	frames = frames[start:]
	t.Logf("selectors=%d geometry=%d extra=%d operations=%v paints=%d", m.selectors, m.drawing, m.extra, h.ops, len(frames))
	if m.selectors != 2 || m.drawing < 2 || m.extra > 1 || tc.want != nil && m.extra != 0 {
		t.Fatal("unexpected model request count")
	}
	final := protocol.ActionDiscardInk
	count := 1
	if tc.want != nil {
		final = "ready"
		count++
	}
	if !slices.Equal(h.ops, []string{protocol.DisplayBegin, "ready", protocol.DisplayBegin, "begin", final}) {
		t.Errorf("unexpected host actions %v", h.ops)
	}
	base := []ink.Point{{X: 40, Y: 40}, {X: 60, Y: 40}}
	for i, scene := range frames {
		if len(scene.Marks) < 1 || len(scene.Marks) > count || scene.Marks[0].Color != "teal" || scene.Marks[0].Square || !slices.Equal(scene.Marks[0].Points, base) {
			t.Fatalf("base or layer count changed at paint %d", i)
		}
		if tc.want != nil && scene.Preview == nil && len(scene.Marks) != 2 {
			t.Fatalf("rollback during valid draw at paint %d", i)
		}
	}
	settled := frames[len(frames)-1]
	if len(settled.Marks) != count || settled.Preview != nil {
		t.Fatal("wrong settled scene")
	}
	if tc.want != nil {
		mark := settled.Marks[1]
		if mark.Width != 4 || mark.Tool != "pen" || mark.Square != (tc.color == "multicolor") || !mark.Square && mark.Color != tc.color || !slices.Equal(mark.Points, tc.want) {
			t.Fatalf("wrong result %+v", mark)
		}
	}
}
