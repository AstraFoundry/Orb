package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/desktop/infrastructure/computer"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

// A disposable display. Never take a snapshot or send any input.
type repairBoard struct {
	board                       computer.DisplayBoard
	scene                       ink.Scene
	commits, clears, unexpected int
}

func newRepairBoard() *repairBoard {
	h := new(repairBoard)
	h.board.Current = func(context.Context) (computer.Display, error) { return computer.Display{ID: 1, W: 1440, H: 900}, nil }
	h.board.Revision = func() uint64 { return 1 }
	h.board.Paint = func(_ context.Context, _ computer.Display, scene ink.Scene, _ uint64) error {
		h.scene = scene
		return nil
	}
	return h
}

func (h *repairBoard) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if name == protocol.ActionDiscardInk {
		if token, ok := arg.(protocol.WindowPreview); ok {
			h.board.Discard(token.Frame)
		}
		return nil, nil
	}
	step, ok := arg.(protocol.ComputerStep)
	if !ok || name != protocol.ActionComputer || (step.Op != protocol.DisplayBegin && step.Op != protocol.DisplayInk && step.Op != protocol.DisplayClear) {
		h.unexpected++
		return nil, fmt.Errorf("unexpected operation %q", name)
	}
	result := h.board.Step(ctx, step)
	if result.Status == "ink_ready" {
		h.commits++
	}
	if result.Status == "cleared" {
		h.clears++
	}
	return json.Marshal(result)
}

type brokenGeometry struct {
	llm.Model
	fail      bool
	failures  int
	readbacks int
}

func (m *brokenGeometry) Stream(ctx context.Context, r llm.Request) (<-chan llm.Delta, error) {
	if len(r.Tools) == 1 && r.Tools[0].Name == "review_readback" {
		m.readbacks++
	}
	if m.fail && len(r.Tools) == 1 && r.Tools[0].Name == realtime.AnnotateScreen {
		m.fail = false
		m.failures++
		return nil, errors.New("injected before first stroke")
	}
	return m.Model.Stream(ctx, r)
}

func TestLiveRepair(t *testing.T) {
	for _, tc := range []struct{ name, draw, edit, again string }{
		{"tree", "画棵圣诞树在桌面上。", "还是不太像，给它添些颜色和彩灯吧。", "继续呀。"},
		{"balloon", "给我画一个热气球。", "把气球改成彩虹条纹的，吊篮留着。", "刚才没弄完的接着来吧！"},
		{"flower", "Sketch a daisy on the overlay.", "Keep the stem but give it petals of different colors.", "Go ahead, finish it."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m, send := liveBoard(t)
			send(tc.draw, false)
			if h.commits != 1 {
				t.Fatal("missing initial drawing")
			}
			m.fail = true
			send(tc.edit, true)
			if m.failures != 1 || h.commits != 1 {
				t.Fatal("revision did not reach geometry")
			}
			send(tc.again, false)
			if h.commits != 2 || len(h.scene.Marks) != 1 || h.scene.Preview != nil {
				t.Fatal("incorrect revision")
			}
			colors := map[string]bool{}
			for _, p := range h.scene.Marks[0].Points {
				if p.Color != "" {
					colors[p.Color] = true
				}
			}
			t.Logf("colors=%d", len(colors))
			if len(colors) < 3 {
				t.Error("missing colors")
			}
			send("我只是想知道你刚才为什么停了，先别改。", false)
			send("刚才你把内部指令念出来了。", false)
			if h.commits != 2 || h.clears != 0 {
				t.Fatal("feedback changed drawing")
			}
			send("清空画布。", false)
			if h.clears != 1 || len(h.scene.Marks) != 0 {
				t.Fatal("failed to clear")
			}
		})
	}
}

func liveBoard(t *testing.T) (*repairBoard, *brokenGeometry, func(string, bool)) {
	t.Helper()
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic repair conversations")
	}
	profile := llm.Profile{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: "brain/deepseek"}
	reg, err := models.NewRegistry([]llm.Profile{profile}, &keychain.Store{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	model, err := reg.Model(profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 140*time.Second)
	t.Cleanup(cancel)
	h := newRepairBoard()
	m := &brokenGeometry{Model: model}
	computer := computerSteps(h)
	provider := cascade.NewCustom(m, &fakes.Hearing{}, &fakes.Speech{})
	t.Cleanup(provider.Close)
	r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{TextOnly: true, Language: "zh-Hans"}, nil, realtime.RuntimeOptions{Profile: realtime.Profile{Screen: "on-demand", Language: "zh-Hans"}, OptionalTools: map[string]realtime.ToolHandler{realtime.AnnotateScreen: annotationTool(h, m, computer)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	send := func(words string, wantError bool) {
		t.Helper()
		if err := r.SendText(words); err != nil {
			t.Fatal(err)
		}
		var spoken strings.Builder
		var stage string
		for {
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case ev, ok := <-r.Events():
				if !ok {
					t.Fatal("closed")
				}
				if ev.Kind == realtime.Error {
					stage = ev.FailureStage
				}
				if ev.Kind == realtime.ResponseText {
					spoken.WriteString(ev.Text)
				}
				if ev.Kind != realtime.ResponseDone {
					continue
				}
				text := spoken.String()
				t.Logf("interrupted=%v commits=%d marks=%d clears=%d reply=%q", ev.Interrupted, h.commits, len(h.scene.Marks), h.clears, string([]rune(text)[:min(60, len([]rune(text)))]))
				if !wantError && strings.TrimSpace(text) == "" || ev.Interrupted != wantError || h.unexpected != 0 || strings.Contains(text, "DSML") || strings.Contains(text, "The host confirmed") {
					t.Fatalf("bad delivery, failure stage %q", stage)
				}
				return
			}
		}
	}

	return h, m, send
}

func TestLiveRepairLayers(t *testing.T) {
	h, m, send := liveBoard(t)
	send("在屏幕左侧画一个红色三角形，只用红色线条。", false)
	send("保留三角形，右侧再单独画一个蓝色方框，只用蓝色线条。", false)
	if h.commits != 2 || len(h.scene.Marks) != 2 {
		t.Fatal("two independent drawings required")
	}
	original := h.scene.Marks[0]
	other := h.scene.Marks[1]
	// A second layer can contain a stray copy of the original subject.
	// Counting layers alone would miss the duplicate.
	checkSide := func(mark ink.Stroke, right bool, color string) {
		t.Helper()
		if mark.Color != color || len(mark.Points) < 4 {
			t.Fatal("incomplete or incorrectly styled outline")
		}
		for _, pt := range mark.Points {
			if right && pt.X < 500 || !right && pt.X > 500 {
				t.Fatal("a layer painted outside its requested half")
			}
		}
	}
	checkSide(original, false, "red")
	checkSide(other, true, "blue")
	untouched := slices.Clone(other.Points)
	send("把最早那个三角形改成绿色，方框原样保留。", false)
	// Typed contours store paint on stroke starts as well as the mark.
	// Require the requested change at both levels and exact coordinates.
	want := slices.Clone(original.Points)
	for i, p := range want {
		if p.Color != "" {
			if p.Color != "red" {
				t.Fatal("unexpected original outline color")
			}
			want[i].Color = "green"
		}
	}
	if len(h.scene.Marks) != 2 || !slices.Equal(want, h.scene.Marks[0].Points) || h.scene.Marks[0].Color != "green" || h.scene.Marks[0].Width != original.Width || h.scene.Marks[0].Square != original.Square || h.scene.Marks[0].Tool != original.Tool || !sameMark(other, h.scene.Marks[1]) {
		t.Fatal("color-only edit changed geometry")
	}
	m.fail = true
	send("把左边那个三角形改成绿色五角星，只画绿色轮廓，右边的方框别动。", true)
	if m.failures != 1 || h.commits != 3 {
		t.Fatal("failed edit reached the board")
	}
	send("继续刚才的修改。", false)
	if h.commits != 4 || len(h.scene.Marks) != 2 || slices.Equal(original.Points, h.scene.Marks[0].Points) || h.scene.Preview != nil || h.scene.Marks[0].Color != "green" || h.scene.Marks[1].Color != other.Color || !slices.Equal(untouched, h.scene.Marks[1].Points) {
		t.Fatal("wrong layer, color or order")
	}
	checkSide(h.scene.Marks[0], false, "green")
	readbacks := m.readbacks
	send("清空画布。", false)
	if len(h.scene.Marks) != 0 || h.clears != 1 {
		t.Fatal("still visible or unexpected clear count")
	}
	if m.readbacks != readbacks {
		t.Fatal("display clearance was sent for foreground window review")
	}
}

func TestLiveInitiativeRepair(t *testing.T) {
	h, _, send := liveBoard(t)
	send("在桌面上画一艘帆船。", false)
	if h.commits != 1 || len(h.scene.Marks) != 1 {
		t.Fatal("missing initial drawing")
	}
	before := slices.Clone(h.scene.Marks[0].Points)
	send("这也叫帆船啊？！", false)
	if h.commits != 2 || len(h.scene.Marks) != 1 || h.scene.Preview != nil || slices.Equal(before, h.scene.Marks[0].Points) {
		t.Fatal("expected one changed drawing in place")
	}
	send("船都不像，先别动。", false)
	if h.commits != 2 || h.clears != 0 || len(h.scene.Marks) != 1 {
		t.Fatal("veto changed the drawing")
	}
}
