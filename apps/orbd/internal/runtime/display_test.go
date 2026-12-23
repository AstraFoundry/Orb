package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/core/application/fakes"
	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/protocol"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/realtime/cascade"
)

const displayPath = `{"points":["400,450","450,400","500,450","550,400","600,450","500,600","400,450"]}`
const redPen = `{"mode":"ink","brush":"pen","color":"red"}`
const freehandMark = `{"op":"ink","ink":{"phase":"ready","seq":0,"id":"one","color":"red","tool":"pen","path":"400,450 450,400 500,450 550,400 600,450 500,600 400,450"}}`

type canvasHost struct {
	steps  []protocol.ComputerStep
	status string
}

func (h *canvasHost) Action(_ context.Context, name string, arg any) (json.RawMessage, error) {
	p, ok := arg.(protocol.ComputerStep)
	if name != protocol.ActionComputer || !ok {
		return nil, fmt.Errorf("unexpected action %q", name)
	}
	h.steps = append(h.steps, p)
	if p == (protocol.ComputerStep{Op: protocol.DisplayBegin}) {
		return json.RawMessage(`{"status":"canvas","frame":"host-private"}`), nil
	}
	if p.Frame == "host-private" {
		switch p.Op {
		case protocol.DisplayInk:
			result := map[string]string{"status": h.status}
			if p.VerifyInk && h.status == "ink_ready" {
				u := *p.Ink
				u.Replace = false
				frame, _, err := (ink.Scene{}).Apply(u)
				if err != nil {
					return nil, err
				}
				result["projection"] = frame.Marks[0].Projection()
			}
			return json.Marshal(result)
		case protocol.DisplayWindow, protocol.DisplayCircle:
			return json.RawMessage(`{"status":"highlighted"}`), nil
		case protocol.DisplayClear:
			return json.RawMessage(`{"status":"cleared"}`), nil
		}
	}
	return nil, fmt.Errorf("unexpected host operation %s", p.Op)
}

type drawingModel struct{ requests []llm.Request }

func (m *drawingModel) Stream(_ context.Context, r llm.Request) (<-chan llm.Delta, error) {
	if decision := fixtureDecision(r, ""); decision != nil {
		return decision, nil
	}
	m.requests = append(m.requests, r)
	out := make(chan llm.Delta, 1)
	switch len(m.requests) {
	case 1:
		out <- llm.Delta{Text: redPen, Done: true}
	case 2:
		out <- llm.Delta{ToolCalls: []llm.ToolCall{{Name: realtime.AnnotateScreen, ID: "draw", Arguments: displayPath}}}
	case 4:
		out <- llm.Delta{Text: `{"supported":true}`, Done: true}
	case 5:
		out <- llm.Delta{Text: `{"mode":"feedback"}`, Done: true}
	case 7:
		out <- llm.Delta{Text: `{"decision":"release"}`, Done: true}
	case 8:
		out <- llm.Delta{Text: `{"mode":"clear"}`, Done: true}
	default:
		out <- llm.Delta{Text: "Understood.", Done: true}
	}
	close(out)
	return out, nil
}

// Exercise real turn classification, schema, cascade, tool gating, daemon,
// and history with a scripted model and a host that cannot take screenshots.
func TestDisplayConversation(t *testing.T) {
	for _, mode := range []string{"live", "on-demand"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			m, h := new(drawingModel), &canvasHost{status: "ink_ready"}
			ear := &fakes.Hearing{}
			provider := cascade.NewCustom(m, ear, &fakes.Speech{})
			defer provider.Close()
			r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{Language: "en", TextOnly: mode != "live"}, nil, realtime.RuntimeOptions{
				Profile: realtime.Profile{Language: "en", Screen: mode},
				OptionalTools: map[string]realtime.ToolHandler{computerTool: computerSteps(h), realtime.AnnotateScreen: annotationTool(h, m, computerSteps(h)),
					"look_at_screen": {Tool: realtime.Tool{Name: "look_at_screen"}, Run: func(context.Context, json.RawMessage) (any, error) { return nil, fmt.Errorf("unexpected screenshot") }},
				}})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			send := func(words string) {
				t.Helper()
				if mode == "live" {
					ear.Emit(application.HearingEvent{Kind: application.SpeechFinal, Text: words})
				} else if err := r.SendText(words); err != nil {
					t.Fatal(err)
				}
				for {
					select {
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					case e, ok := <-r.Events():
						if !ok {
							t.Fatal("runtime stopped")
						}
						if e.Kind == realtime.ResponseDone {
							if e.Interrupted {
								t.Fatal("interrupted turn", words)
							}
							return
						}
					}
				}
			}
			if mode == "live" {
				send("你在我的屏幕上面画一个爱心，随便在哪一个位置。")
			} else {
				send("给我画个爱心。")
			}
			send("你画哪了？")
			send("清空画布。")
			if len(h.steps) != 4 || h.steps[0].Op != protocol.DisplayBegin || h.steps[1].Op != protocol.DisplayInk || h.steps[1].Ink.Color != "red" || h.steps[2].Op != protocol.DisplayBegin || h.steps[3].Op != protocol.DisplayClear {
				t.Fatalf("unexpected steps %+v", h.steps)
			}
			if len(m.requests) != 9 {
				t.Fatalf("model calls: %d", len(m.requests))
			}
			for i, req := range m.requests {
				if req.WindowPreview != nil {
					t.Fatal("unexpected window preview")
				}
				if i == 3 {
					if len(req.Tools) != 1 || req.Tools[0].Name != "verify_drawing_report" || !req.RequireTool || !strings.Contains(req.Messages[1].Content, `"confirmed_change"`) {
						t.Fatal("missing drawing verification")
					}
					continue
				}
				if i == 6 {
					if len(req.Tools) != 1 || req.Tools[0].Name != "review_draft" || !req.RequireTool {
						t.Fatal("missing isolated speech review")
					}
					continue
				}
				if i == 0 || i == 4 || i == 7 {
					if len(req.Tools) != 1 || req.Tools[0].Name != "select_context" {
						t.Fatal("unexpected selection capability", i)
					}
					continue
				}
				if i != 1 {
					if len(req.Tools) != 0 {
						t.Fatal("follow-up tools")
					}
					continue
				}
				if len(req.Tools) != 1 || req.Tools[0].Name != realtime.AnnotateScreen {
					t.Fatal("scope", i)
				}
				props := req.Tools[0].Parameters["properties"].(map[string]any)
				if len(props) != 1 || props["points"] == nil || !req.StreamArguments {
					t.Fatal(props)
				}
			}
			history, _ := json.Marshal(m.requests[5].Messages[1:])
			if !strings.Contains(m.requests[5].Messages[0].Content, `"committed"`) || strings.Contains(string(history), "primary display overlay") || strings.Contains(string(history), "host-private") || strings.Contains(string(history), "400,450") {
				t.Fatalf("incorrect history: %s", history)
			}
		})
	}
}

func TestDisplayToolNeverForwardsInputOrPrivateOperations(t *testing.T) {
	h := &canvasHost{status: "display_unconfirmed"}
	tool := computerSteps(h)
	turn := realtime.ToolTurn{ID: 1, User: true, DisplayDrawing: true, GuidanceOnly: true}
	run := func(body string) string {
		out, err := tool.Run(realtime.WithToolTurn(t.Context(), turn), json.RawMessage(body))
		if err != nil {
			t.Fatal(err)
		}
		result, _ := json.Marshal(out)
		return string(result)
	}
	for _, body := range []string{`{"op":"display_begin"}`, `{"op":"display_clear"}`, `{"op":"clear"}`, `{"op":"observe"}`, `{"op":"prime"}`, `{"op":"stop"}`, `{"op":"click","target":1}`, strings.Replace(freehandMark, `"id"`, `"anchor":"caption","id"`, 1), strings.Replace(freehandMark, `"ink":`, `"target":1,"ink":`, 1)} {
		if result := run(body); !strings.Contains(result, "error") {
			t.Error(result)
		}
	}
	if len(h.steps) > 0 {
		t.Fatal("host reached", h.steps)
	}
	turn.ID++
	got := run(freehandMark)
	if !strings.Contains(got, "display_unconfirmed") || strings.Contains(got, "ink_ready") || strings.Contains(got, "host-private") {
		t.Fatal(got)
	}
	run(freehandMark)
	if len(h.steps) != 2 {
		t.Fatal("unconfirmed draw repeated", h.steps)
	}
}

func TestCircleRequestOnlyAuthorizesOneLocalLookup(t *testing.T) {
	h := &canvasHost{}
	tool := annotationTool(h, nil, computerSteps(h))
	ctx := realtime.WithToolTurn(t.Context(), realtime.ToolTurn{ID: 1, User: true})
	for _, body := range []string{`{"op":"display_begin"}`, `{"op":"display_region"}`, `{"op":"click","target":1}`, `{"op":"text","subject":"example","target":1}`, `{"op":"text","subject":"example","frame":"private"}`, `{"op":"text","subject":""}`} {
		if _, err := tool.Run(ctx, json.RawMessage(body)); err == nil {
			t.Fatal(body)
		}
	}
	if len(h.steps) != 0 {
		t.Fatal("unexpected host action")
	}
	raw := json.RawMessage(`{"op":"text","subject":"example"}`)
	got, err := tool.Run(ctx, raw)
	if err != nil || !strings.Contains(fmt.Sprint(got), "highlighted") || strings.Contains(fmt.Sprint(got), "host-private") {
		t.Fatal(got, err)
	}
	if _, err := tool.Run(ctx, raw); err == nil || len(h.steps) != 2 || h.steps[1].Op != protocol.DisplayCircle {
		t.Fatal("duplicate lookup", h.steps)
	}
}

// The fixture accepts only a single display lease. There is no screenshot
// source, account history, window control, or actual desktop in this test.
type strokeHost struct {
	scene   ink.Scene
	packets int
}

func (h *strokeHost) Action(ctx context.Context, name string, arg any) (json.RawMessage, error) {
	if name == protocol.ActionDiscardInk {
		return nil, nil
	}
	step, ok := arg.(protocol.ComputerStep)
	if !ok || name != protocol.ActionComputer {
		return nil, fmt.Errorf("unexpected action %q", name)
	}
	if step.Op == protocol.DisplayBegin && h.packets == 0 {
		return json.RawMessage(`{"status":"canvas","frame":"local"}`), nil
	}
	if step.Op != protocol.DisplayInk || step.Frame != "local" || step.Ink == nil {
		return nil, fmt.Errorf("unexpected drawing operation")
	}
	next, paint, err := h.scene.Apply(*step.Ink)
	if err != nil || !paint {
		return nil, fmt.Errorf("bad drawing packet")
	}
	h.packets++
	h.scene = next
	return json.Marshal(map[string]string{"status": "ink_" + step.Ink.Phase})
}

func TestLiveMulticolorDrawing(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_VISUAL_MODEL_IT") != "1" || os.Getenv("ORB_STROKE_IT") != "1" {
		t.Skip("live drawing model is opt-in")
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
	for _, tc := range []struct{ name, words string }{
		{"poop", "画一个彩色便便。"},
		{"balloon", "在屏幕中央画一个彩色的热气球，要有吊篮和系绳。"},
		{"flower", "画一朵有彩色花瓣、黄色花心、绿色叶子和茎的花。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			h := new(strokeHost)
			computer := computerSteps(h)
			provider := cascade.NewCustom(model, &fakes.Hearing{}, &fakes.Speech{})
			defer provider.Close()
			r, err := realtime.OpenRuntime(ctx, provider, realtime.Config{TextOnly: true}, nil, realtime.RuntimeOptions{Profile: realtime.Profile{Screen: "on-demand", Language: "zh-Hans"}, OptionalTools: map[string]realtime.ToolHandler{computerTool: computer, realtime.AnnotateScreen: annotationTool(h, model, computer)}})
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if err := r.SendText(tc.words); err != nil {
				t.Fatal(err)
			}
			for {
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case e, ok := <-r.Events():
					if !ok {
						t.Fatal("session closed")
					}
					if e.Kind != realtime.ResponseDone {
						continue
					}
					if e.Interrupted || len(h.scene.Marks) != 1 || h.scene.Preview != nil {
						t.Fatal("no final drawing", h.packets)
					}
					mark := h.scene.Marks[0]
					strokes := 0
					colors := map[string]bool{}
					for i, p := range mark.Points {
						if i == 0 || p.Move {
							strokes++
							color := p.Color
							if color == "" {
								color = mark.Color
							}
							colors[color] = true
						}
					}
					t.Logf("packets=%d strokes=%d points=%d colors=%d", h.packets, strokes, len(mark.Points), len(colors))
					if strokes < 3 || len(colors) < 3 || h.packets < 2 {
						t.Error("expected a streamed multicolor picture")
					}
					return
				}
			}
		})
	}
}

type movingPicture struct {
	regions, looks int
	receipt        string
	discarded      string
}

func (m *movingPicture) Action(_ context.Context, name string, arg any) (json.RawMessage, error) {
	if name == protocol.ActionDiscardInk {
		m.discarded = arg.(protocol.WindowPreview).Frame
		return nil, nil
	}
	p := arg.(protocol.ComputerStep)
	switch p.Op {
	case protocol.DisplayBegin:
		return json.RawMessage(`{"status":"canvas","frame":"A"}`), nil
	case protocol.DisplaySnapshot:
		if p.Frame != string(rune('A'+m.regions)) {
			return nil, fmt.Errorf("token reused")
		}
		return json.Marshal(protocol.ScreenSnapshot{Image: []byte(p.Frame)})
	case protocol.DisplayRegion:
		m.regions++
		if p.Region.Left != m.regions*100 {
			return nil, fmt.Errorf("stale region")
		}
		if m.regions == 1 {
			return json.RawMessage(m.receipt), nil
		}
		return json.RawMessage(`{"status":"highlighted"}`), nil
	}
	return nil, fmt.Errorf("unexpected step %s", p.Op)
}

func (m *movingPicture) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if decision := fixtureDecision(req, ""); decision != nil {
		return decision, nil
	}
	m.looks++
	if len(req.Tools) != 0 || string(req.Messages[1].Images[0]) != string(rune('A'+m.looks-1)) {
		return nil, fmt.Errorf("missing new picture")
	}
	out := make(chan llm.Delta, 1)
	out <- llm.Delta{Done: true, Text: fmt.Sprintf(`{"status":"located","box":[%d,100,400,400]}`, m.looks*100)}
	close(out)
	return out, nil
}

func TestRelocateOnlyWhenHostRenewsUnpaintedRegion(t *testing.T) {
	for _, tc := range []struct {
		receipt string
		renewed bool
	}{
		{`{"status":"display_changed: drawing cancelled","diagnostic":"region_moved","frame":"B"}`, true},
		{`{"status":"display_changed: drawing cancelled","diagnostic":"region_moved","frame":"A"}`, false},
		{`{"status":"display_changed: drawing cancelled"}`, false},
		{`{"status":"display_unconfirmed","frame":"B"}`, false},
	} {
		m := &movingPicture{receipt: tc.receipt}
		result, err := locateDisplay(t.Context(), m, m, "tower")
		if err != nil || m.looks != m.regions || (m.looks == 2) != tc.renewed || strings.Contains(fmt.Sprint(result), "highlighted") != tc.renewed || (m.discarded == "A") == tc.renewed {
			t.Fatal(tc, m, result, err)
		}
	}
}
