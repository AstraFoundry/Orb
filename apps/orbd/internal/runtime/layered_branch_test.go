package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// Interrupt a staged preview, block the compositor just before presenting
// a complete replacement, or withhold the receipt after the actual commit.
// Only the superseding user turn may release the blocked host command.
type branchHost struct {
	layerHost
	actionMu    sync.Mutex
	pause       atomic.Bool
	barrier     chan string
	phase       string
	afterCommit bool
	rejected    atomic.Bool
}

func (h *branchHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	h.actionMu.Lock()
	defer h.actionMu.Unlock()
	if p, ok := arg.(protocol.ComputerStep); ok && p.Ink != nil {
		h.phase = p.Ink.Phase
	}
	data, err := h.layerHost.Action(ctx, name, arg)
	if err == nil {
		var result computer.Result
		if json.Unmarshal(data, &result) == nil {
			if result.Status == "ink_begin" && !h.afterCommit && h.pause.Swap(false) {
				h.barrier <- "staged"
				<-ctx.Done()
			}
			if result.Status == "ink_ready" && h.afterCommit && h.pause.Swap(false) {
				h.barrier <- "committed_before_receipt"
				<-ctx.Done()
			}
			if p, ok := arg.(protocol.ComputerStep); ok && p.PriorInk != "" && strings.HasPrefix(result.Status, "display_changed:") {
				h.rejected.Store(true)
			}
		}
	}
	return data, err
}

func sameMark(a, b ink.Stroke) bool {
	return a.Tool == b.Tool && a.Color == b.Color && a.Text == b.Text && a.Width == b.Width && a.Square == b.Square && slices.Equal(a.Points, b.Points)
}

func runLayeredBranch(t *testing.T, model llm.Model, afterCommit bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 110*time.Second)
	defer cancel()
	h := &branchHost{barrier: make(chan string, 1), afterCommit: afterCommit}
	h.board.Current = func(context.Context) (computer.Display, error) { return computer.Display{ID: 1, W: 1600, H: 1000}, nil }
	h.board.Revision = func() uint64 { return 1 }
	h.board.Paint = func(ctx context.Context, _ computer.Display, scene ink.Scene, _ uint64) error {
		if !h.afterCommit && h.pause.Swap(false) {
			if scene.Preview != nil || len(scene.Marks) != 2 || scene.Marks[1].Color != "purple" || h.phase != "ready" {
				t.Error("replacement reached the compositor incomplete or with the wrong style")
			}
			h.barrier <- h.phase
			<-ctx.Done()
			return ctx.Err()
		}
		h.record(scene)
		return nil
	}
	provider := cascade.NewCustom(model, &fakes.Hearing{}, &fakes.Speech{})
	defer provider.Close()
	tool := computerSteps(h)
	rt, err := realtime.OpenRuntime(ctx, provider, realtime.Config{TextOnly: true, Language: "zh-Hans"}, nil, realtime.RuntimeOptions{Profile: realtime.Profile{Screen: "on-demand", Language: "zh-Hans"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: tool, realtime.AnnotateScreen: annotationTool(h, model, tool)}})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	staged := false
	turn := func(name, words string, interrupt bool) string {
		t.Helper()
		h.pause.Store(interrupt)
		if err := rt.SendText(words); err != nil {
			t.Fatal(name, err)
		}
		var answer strings.Builder
		for {
			select {
			case <-ctx.Done():
				t.Fatal(name, ctx.Err())
			case phase := <-h.barrier:
				if !interrupt {
					t.Fatal("late compositor event")
				}
				staged = phase == "staged"
				t.Logf("%s interrupted during %s", name, phase)
				return ""
			case ev, ok := <-rt.Events():
				if afterCommit && name == "correction" && ev.Kind == realtime.Error && ev.FailureStage == "canvas_result" {
					return ""
				}
				if !ok || ev.Kind == realtime.Error {
					t.Fatalf("%s failed at %s", name, ev.FailureStage)
				}
				if ev.Kind == realtime.ResponseText {
					answer.WriteString(ev.Text)
				}
				if ev.Kind == realtime.ResponseDone && !ev.Interrupted {
					if interrupt {
						frames, opens := h.snapshot()
						t.Fatalf("%s missing interruptible replacement, begins=%d frames=%d reply=%q", name, len(opens), len(frames), answer.String())
					}
					return answer.String()
				}
			}
		}
	}
	check := func(name string, n int) []ink.Stroke {
		t.Helper()
		frames, _ := h.snapshot()
		if len(frames) == 0 {
			t.Fatal(name, "no frames")
		}
		s := frames[len(frames)-1]
		if s.Preview != nil || len(s.Marks) != n {
			t.Fatalf("%s: %d layers, preview=%t", name, len(s.Marks), s.Preview != nil)
		}
		return s.Marks
	}
	turn("base", "在桌面左侧画一个蓝色空心矩形。", false)
	base := check("base", 1)[0]
	baseFrames, _ := h.snapshot()
	turn("branch", "保留左侧矩形，在桌面右边单独再画一个绿色空心三角形。", false)
	branch := check("branch", 2)[1]
	if base.Color != "blue" || branch.Color != "green" || len(branch.Points) < 3 || branch.Points[0].X <= 500 {
		t.Fatal("wrong initial layers")
	}
	before, begins := h.snapshot()
	answer := turn("question", "顺便问个算术题，七加八等于多少？只用阿拉伯数字回答。", false)
	after, opens := h.snapshot()
	if !strings.Contains(answer, "15") || len(before) != len(after) || len(begins) != len(opens) {
		t.Fatal("question was unanswered or changed artwork")
	}
	turn("redesign", "把右边那个三角形换成一个紫色的圆形轮廓。", true)
	turn("correction", "改一下，右边还是保留原来的三角形，只把它的线条换成橙色，形状和位置保持原样。", false)
	corrected := check("correction", 2)[1]
	frames, _ := h.snapshot()
	if afterCommit {
		if !h.rejected.Load() || corrected.Color != "purple" || !sameMark(frames[len(frames)-1].Marks[0], base) {
			t.Fatal("lost receipt revived the retired key or disturbed surviving artwork")
		}
		return
	}
	changed := branch
	changed.Color = "orange"
	changed.Points = slices.Clone(branch.Points)
	for i, pt := range changed.Points {
		if pt.Color != "" {
			if pt.Color != "green" {
				t.Fatal("unexpected stroke color before recolor")
			}
			changed.Points[i].Color = "orange"
		}
	}
	if !sameMark(corrected, changed) {
		t.Fatalf("correction changed the wrong drawing, got %s with %d points", corrected.Color, len(corrected.Points))
	}
	cancelled := frames[len(before):]
	if staged {
		if len(cancelled) != 1 {
			t.Fatal("staged preview or discard disturbed the original artwork")
		}
	} else if len(cancelled) != 2 || cancelled[0].Preview != nil || len(cancelled[0].Marks) != 2 || !sameMark(cancelled[0].Marks[1], branch) {
		t.Fatal("failed paint did not restore the complete original")
	}
	if last := cancelled[len(cancelled)-1]; last.Preview != nil || !sameMark(last.Marks[1], changed) {
		t.Fatal("correction was not presented atomically")
	}
	turn("return", "回到最早那个蓝框，在它的中心写上红色文字「Atlas」。", false)
	label := check("return", 3)[2]
	turn("label", "刚写的那行字单独换成绿色，位置大小不变。", false)
	final := check("label", 3)[2]
	all, opens := h.snapshot()
	for i, scene := range all[len(baseFrames):] {
		if len(scene.Marks) < 1 || !sameMark(scene.Marks[0], base) {
			t.Fatalf("base disturbed at frame %d", i)
		}
	}
	for i, scene := range all[len(frames):] {
		if len(scene.Marks) < 2 || !sameMark(scene.Marks[1], corrected) {
			t.Fatalf("branch disturbed at frame %d", i)
		}
	}
	if len(opens) != 6 || opens[4].PriorInk != base.ID || label.Tool != "text" || label.Text != "Atlas" || label.Color != "red" || len(label.Points) != 1 {
		t.Fatal("wrong label or anchor")
	}
	label.Color = "green"
	if !sameMark(final, label) {
		t.Fatal("recolor shifted or rewrote the label")
	}
	x0, y0, x1, y1 := 1000, 1000, 0, 0
	for _, p := range base.Points {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	x, y := (x0+x1)/2, (y0+y1)/2
	at := label.Points[0]
	if x >= 450 || max(x-at.X, at.X-x) > (x1-x0)/10 || max(y-at.Y, at.Y-y) > (y1-y0)/10 {
		t.Fatal("label missed the original rectangle")
	}
	t.Logf("frames=%d layers=3 center=(%d,%d) label=(%d,%d)", len(all), x, y, at.X, at.Y)
}

// Reproduce providers that deliver geometry only at completion. Both
// modes use the real provider for every decision and every point.
type finalGeometryModel struct{ llm.Model }

func (m finalGeometryModel) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	req.StreamArguments = false
	return m.Model.Stream(ctx, req)
}

func TestLiveLayeredBranch(t *testing.T) {
	model := liveLayerModel(t)
	t.Run("stream", func(t *testing.T) { runLayeredBranch(t, model, false) })
	t.Run("final", func(t *testing.T) { runLayeredBranch(t, finalGeometryModel{model}, false) })
}

type branchScript struct {
	decision, geometry int
	finalOnly          bool
	mixedReplacement   bool
}

func (s *branchScript) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if out := fixtureDecision(req, ""); out != nil {
		return out, nil
	}
	out := make(chan llm.Delta, 2)
	defer close(out)
	if len(req.Tools) == 0 {
		out <- llm.Delta{Text: "15", Done: true}
		return out, nil
	}
	switch req.Tools[0].Name {
	case "review_draft":
		out <- llm.Delta{Text: `{"decision":"release"}`, Done: true}
	case "select_context":
		if s.mixedReplacement && s.decision == 3 {
			// An invalid drawing proposal used to finish the turn as
			// conversation, without a preview that the user could interrupt.
			s.mixedReplacement = false
			out <- llm.Delta{Text: `{"mode":"ink","color":"purple","drawing":{"edit":"replace_layer","layer":2,"color":"purple","design":"right circle","caption":"Circle."}}`, Done: true}
			return out, nil
		}
		choices := []string{
			`{"mode":"ink","drawing":{"edit":"add_separate","color":"blue","design":"left rectangle","caption":"Rectangle."}}`,
			`{"mode":"ink","drawing":{"edit":"add_separate","color":"green","design":"right triangle","caption":"Triangle."}}`,
			`{"mode":"conversation"}`,
			`{"mode":"ink","drawing":{"edit":"replace_layer","layer":2,"color":"purple","design":"right circle","caption":"Circle."}}`,
			`{"mode":"ink","drawing":{"edit":"recolor","layer":2,"color":"orange","caption":"Orange."}}`,
			`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"brush":"text","color":"red","design":"Atlas","caption":"Atlas."}}`,
			`{"mode":"ink","drawing":{"edit":"recolor","layer":3,"color":"green","caption":"Green."}}`,
		}
		if s.decision >= len(choices) {
			return nil, fmt.Errorf("unexpected selector")
		}
		out <- llm.Delta{Text: choices[s.decision], Done: true}
		s.decision++
	case realtime.AnnotateScreen:
		geometry := []string{
			`{"points":["100,300","400,300","400,700","100,700","100,300"]}`,
			`{"points":["750,300","900,700","600,700","750,300"]}`,
			`{"points":["600,500","750,350","900,500","750,650","600,500"]}`,
			`{"x":250,"y":500,"text":"Atlas"}`,
		}
		if s.geometry >= len(geometry) {
			return nil, fmt.Errorf("unexpected redraw")
		}
		// The same provider call ID is valid in a new response.
		call := llm.ToolCall{ID: "draw", Name: realtime.AnnotateScreen, Arguments: geometry[s.geometry]}
		if s.geometry == 2 && !s.finalOnly {
			part := call
			part.Arguments = `{"points":["600,500","750,350",`
			out <- llm.Delta{ArgumentFragment: &part}
		}
		out <- llm.Delta{ToolCalls: []llm.ToolCall{call}, Done: true}
		s.geometry++
	default:
		return nil, fmt.Errorf("unexpected model tool %s", req.Tools[0].Name)
	}
	return out, nil
}

func TestLayeredBranch(t *testing.T) {
	for _, mode := range []string{"stream", "final", "mixed_replacement", "lost_receipt"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				runLayeredBranch(t, &branchScript{finalOnly: mode != "stream", mixedReplacement: mode == "mixed_replacement"}, mode == "lost_receipt")
			})
		})
	}
}
