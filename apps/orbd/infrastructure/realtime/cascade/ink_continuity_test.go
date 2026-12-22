package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestRecolorKeepsOriginalProjectionAfterParentReplacement(t *testing.T) {
	s := new(session)
	draw := func(id string, c turnContext, args string) ink.Update {
		r := new(response)
		s.active = r
		c = s.prepareCanvas(r, c, "synthetic")
		if c.Mode != "ink" {
			t.Fatal(c)
		}
		if c.Edit == "recolor" {
			var ok bool
			args, ok = r.previous.recolored(c.Color)
			if !ok {
				t.Fatal()
			}
		}
		sk := &inkStream{display: c.displayStyle(), detail: c.detail, grid: c.grid}
		calls := []llm.ToolCall{{ID: id, Name: realtime.AnnotateScreen, Arguments: args}}
		if !sk.finishDisplay(calls) {
			t.Fatal(id)
		}
		r.nextInk, r.contours = sk.display.ID, sk.contours
		s.recordCanvas(r, `{"status":"ink_ready","finish":true}`)
		var packet inkPacket
		if err := json.Unmarshal([]byte(calls[0].Arguments), &packet); err != nil {
			t.Fatal(err)
		}
		return packet.Ink
	}
	draw("base", turnContext{Mode: "ink", Edit: "add_separate", Color: "multicolor"}, `{"strokes":[{"color":"red","fill":false,"path":"M 75 100 L 125 100"},{"color":"blue","fill":false,"path":"M 100 75 L 100 125"}]}`)
	before := draw("child", turnContext{Mode: "ink", Edit: "add_detail", Layer: 1, Color: "green"}, `{"strokes":[{"color":"green","fill":false,"path":"M 100 100 L 120 120"}]}`)
	draw("new-base", turnContext{Mode: "ink", Edit: "replace_layer", Layer: 1, Color: "blue"}, `{"points":["75,100","125,100"]}`)
	after := draw("child-recolor", turnContext{Mode: "ink", Edit: "recolor", Layer: 2, Color: "red"}, "")
	if !before.Square || before.Square != after.Square || strings.Replace(before.Path, "green", "red", 1) != after.Path || s.canvas.Layers[1].On != 0 {
		t.Fatal("recolor changed the position or reattached to the replacement")
	}
}

func TestReviseAfterGridReplacementAndRetry(t *testing.T) {
	s := new(session)
	s.recordCanvas(&response{nextInk: "base", drawing: &canvasPlan{Color: "multicolor", square: true}, contours: placementBase}, `{"status":"ink_ready","finish":true}`)
	prepare := func(choice turnContext) (*response, turnContext) {
		r := new(response)
		s.active = r
		return r, s.prepareCanvas(r, choice, "synthetic")
	}
	r, choice := prepare(turnContext{Mode: "ink", Edit: "add_detail", Layer: 1, Color: "red"})
	if choice.grid == nil {
		t.Fatal("missing initial grid")
	}
	r.nextInk = "child"
	r.contours = `{"strokes":[{"row":1,"symbols":" ★ ","color":"red"}]}`
	s.recordCanvas(r, `{"status":"ink_ready","finish":true}`)
	replacement, _ := prepare(turnContext{Mode: "ink", Edit: "replace_layer", Layer: 1, Brush: "text", Color: "green"})
	replacement.nextInk = "replacement"
	replacement.contours = `{"points":["100,100"]}`
	s.recordCanvas(replacement, `{"status":"ink_ready","finish":true}`)
	prepare(turnContext{Mode: "ink", Edit: "replace_layer", Layer: 2, Color: "red"})
	retry, c := prepare(turnContext{Mode: "ink", Edit: "resume"})
	if c.grid == nil || !c.square || retry.base == nil || retry.base.contours != placementBase || !retry.drawing.detached || retry.priorInk != "child" || retry.inkBase != "" {
		t.Fatal("lost either original frame or child replacement scope")
	}
	if _, ok := c.grid.contours(retry.previous.contours, true, 0); !ok {
		t.Fatal("original placement no longer valid")
	}
}

func TestLabelRelativeToConfirmedGeometry(t *testing.T) {
	for _, square := range []bool{false, true} {
		s := new(session)
		base := `{"points":["50,50","60,60"]}`
		if square {
			base = placementBase
		}
		s.recordCanvas(&response{nextInk: "base", drawing: &canvasPlan{Color: "red", square: square}, contours: base}, `{"status":"ink_ready","finish":true}`)
		r := new(response)
		s.active = r
		c := s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "add_detail", Layer: 1, Color: "blue", Brush: "text"}, "label on mark")
		if c.Mode != "ink" || r.inkBase != "base" || r.priorInk != "" || c.grid != nil {
			t.Fatal("incorrect label scope")
		}
		tool := c.displayTool(realtime.Tool{Name: realtime.AnnotateScreen})
		if tool.Parameters["properties"].(map[string]any)["text"] == nil {
			t.Fatal("missing literal text field")
		}
		sk := &inkStream{display: c.displayStyle(), detail: c.detail, grid: c.grid}
		calls := []llm.ToolCall{{ID: "label", Name: tool.Name, Arguments: `{"x":55,"y":55,"text":"Apex"}`}}
		if !sk.finishDisplay(calls) {
			t.Fatal("lost label")
		}
		var packet inkPacket
		if err := json.Unmarshal([]byte(calls[0].Arguments), &packet); err != nil {
			t.Fatal(err)
		}
		if packet.Ink.Square != square || packet.Ink.Tool != "text" || packet.Ink.Color != "blue" || packet.Ink.Path != "55,55" || packet.Ink.Text != "Apex" {
			t.Fatal("label projection or style changed")
		}
		r.nextInk, r.contours, r.drawing.label = sk.display.ID, sk.contours, sk.label
		s.recordCanvas(r, `{"status":"ink_ready","finish":true}`)
		if len(s.canvas.Layers) != 2 || s.canvas.Layers[1].Anchor || s.canvas.Layers[1].plan.contours != `{"points":["55,55"]}` {
			t.Fatal("wrong retained label position")
		}
		for _, color := range []string{"red", "green"} {
			catalog, err := json.Marshal(s.canvas)
			if err != nil || strings.Contains(string(catalog), "Apex") {
				t.Fatal("private label arguments leaked into the layer catalog")
			}
			r := new(response)
			s.active = r
			choice := s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "recolor", Layer: 2, Color: color}, "change label color")
			if choice.Mode != "ink" || choice.Brush != "text" || r.priorInk != packet.Ink.ID || r.inkBase != "" || r.previous == nil {
				t.Fatal("wrong label revision target")
			}
			args, ok := r.previous.recolored(color)
			calls := []llm.ToolCall{{ID: "revision", Name: tool.Name, Arguments: args}}
			sk := &inkStream{display: choice.displayStyle(), detail: choice.detail, grid: choice.grid}
			if !ok || !sk.finishDisplay(calls) {
				t.Fatal("failed to replay label")
			}
			want := packet.Ink
			want.Color, want.ID = color, sk.display.ID
			packet = inkPacket{}
			if err := json.Unmarshal([]byte(calls[0].Arguments), &packet); err != nil || packet.Ink != want {
				t.Fatal("recolor changed the label or its position")
			}
			r.nextInk, r.contours, r.drawing.label = sk.display.ID, sk.contours, sk.label
			s.recordCanvas(r, `{"status":"ink_ready","finish":true}`)
		}
	}
}

func TestLabelRequiresOneTypedOrigin(t *testing.T) {
	for _, raw := range []string{
		`{"points":["250","500"],"text":"North"}`,
		`{"x":"250","y":500,"text":"North"}`,
		`{"x":250,"y":500,"text":"North","op":"click"}`,
		`{"x":250,"y":500,"text":"North","color":"blue"}`,
		`{"x":250,"y":500,"x":200,"text":"North"}`,
		`{"x":250,"text":"North"}`,
		`{"y":500,"text":"North"}`,
		`{"x":-1,"y":500,"text":"North"}`,
		`{"x":250,"y":1001,"text":"North"}`,
		`{"x":250,"y":500,"text":""}`,
	} {
		p := &inkStream{display: (turnContext{Brush: "text"}).displayStyle()}
		if p.finishDisplay([]llm.ToolCall{{ID: "label", Name: realtime.AnnotateScreen, Arguments: raw}}) || p.label != "" || p.contours != "" {
			t.Fatalf("accepted malformed label: %s", raw)
		}
	}
}

func TestExpiredPreviewCannotResume(t *testing.T) {
	reply := func(id, name, args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{ID: id, Name: name, Arguments: args}}}}
	}
	const prefix = `{"strokes":[{"color":"red","fill":false,"path":"M 120 225 L 180 225"},`
	const end = `{"color":"red","fill":false,"path":"M 120 200 L 180 200"}]}`
	sketch := func() []llm.Delta {
		return []llm.Delta{{ArgumentFragment: &llm.ToolCall{ID: "overlay", Name: realtime.AnnotateScreen, Arguments: prefix}}, {ArgumentFragment: &llm.ToolCall{ID: "overlay", Name: realtime.AnnotateScreen, Arguments: end}}, {Done: true, ToolCalls: []llm.ToolCall{{ID: "overlay", Name: realtime.AnnotateScreen, Arguments: prefix + end}}}}
	}
	model := &scriptModel{script: [][]llm.Delta{
		reply("select", "select_context", `{"mode":"ink","drawing":{"edit":"add_separate","design":"line","color":"blue","caption":"Line."}}`),
		reply("base", realtime.AnnotateScreen, `{"points":["100,100","200,200"]}`),
		reply("select", "select_context", `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"design":"two red lines","color":"red","caption":"Bars."}}`), sketch(),
		reply("select", "select_context", `{"mode":"ink","drawing":{"edit":"resume","caption":"Bars."}}`), {{Text: "No drawing is pending.", Done: true}},
	}}
	var shared DesktopContinuation
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	p.Continuation = &shared
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	if err = ss.SendText("Draw a line."); err != nil {
		t.Fatal(err)
	}
	call := waitEvent(t, ss, realtime.ToolCall)
	var packet inkPacket
	if err = json.Unmarshal([]byte(call.Arguments), &packet); err != nil {
		t.Fatal(err)
	}
	if err = ss.RespondTool(call.CallID, `{"status":"ink_ready","id":"`+packet.Ink.ID+`","finish":true}`); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	if err = ss.SendText("Add two bars across the line."); err != nil {
		t.Fatal(err)
	}
	call = waitEvent(t, ss, realtime.ToolCall)
	if !call.InkPreview || call.InkBase != packet.Ink.ID {
		t.Fatal("unexpected preview")
	}
	if err = ss.RespondTool(call.CallID, `{"error":"display_changed: canvas update not confirmed. Stop without repeating."}`); err != nil {
		t.Fatal(err)
	}
	if state := ss.(*session).canvasSnapshot(); state != nil {
		t.Fatal("preserved a stale pending drawing")
	}
	shared.mu.Lock()
	retained := len(shared.canvas.Layers)
	shared.mu.Unlock()
	if retained != 0 {
		t.Fatal("preserved a stale shared anchor")
	}
	if ev := waitEvent(t, ss, realtime.Error); ev.FailureStage != "canvas_result" {
		t.Fatal(ev.FailureStage)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	if err = ss.SendText("Continue."); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	reqs := model.requests()
	if len(reqs) != 6 || len(reqs[5].Tools) != 0 {
		t.Fatal("offered drawing tools to a stale continuation")
	}
}

func TestInterruptedRevisionOnlyRechecksItsOldKey(t *testing.T) {
	for _, edit := range []string{"replace_layer", "recolor", "replace_latest", "add_detail", "resume"} {
		for _, layer := range []int{1, 2} {
			s := new(session)
			for _, name := range []string{"base", "branch"} {
				s.recordCanvas(&response{nextInk: name, drawing: &canvasPlan{brush: "pen", Color: "green"}, contours: `{"points":["100,200","150,200"]}`}, `{"status":"ink_ready","finish":true}`)
			}
			s.canvas.Uncertain = true
			r := &response{priorInk: "branch", canvasCall: "revision"}
			s.canvas.interruptRevision(r)
			if s.canvas.InterruptedLayer != 0 {
				t.Fatal("a settled call became eligible")
			}
			r.outputs = map[string]chan string{"revision": make(chan string)}
			s.canvas.interruptRevision(r)
			next := new(response)
			s.active = next
			got := s.prepareCanvas(next, turnContext{Mode: "ink", Edit: edit, Layer: layer, Color: "orange"}, "synthetic")
			want := layer == 2 && (edit == "replace_layer" || edit == "recolor")
			if (got.Mode == "ink") != want || !s.canvas.Uncertain || next.inkBase != "" || want && next.priorInk != "branch" {
				t.Fatalf("edit=%s layer=%d mode=%s target=%q", edit, layer, got.Mode, next.priorInk)
			}
		}
	}
}

func TestDetailedPlacementSurvivesSelection(t *testing.T) {
	// A real selector returned a valid placement with a 368-character
	// description. Keep its full contents and the original layer binding.
	for _, n := range []int{368, maxDesignRunes, maxDesignRunes + 1} {
		design := strings.Repeat("a", n)
		raw := `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"color":"multicolor","design":"` + design + `","connected":false,"caption":"Placed."}}`
		c, err := decodeContext([]byte(raw))
		if n > maxDesignRunes {
			if err == nil {
				t.Fatal("unbounded drawing description")
			}
			continue
		}
		if err != nil || c.Mode != "ink" || c.Edit != "add_detail" || c.Design != design || c.Layer != 1 {
			t.Fatal("lost placement intent", n, err)
		}
		s := new(session)
		s.recordCanvas(&response{nextInk: "base", drawing: &canvasPlan{Color: "multicolor", square: true}, contours: placementBase}, `{"status":"ink_ready","finish":true}`)
		r := new(response)
		s.active = r
		if got := s.prepareCanvas(r, c, "fill this grid"); got.grid == nil || r.inkBase != "base" || r.drawing == nil || r.drawing.Design != design {
			t.Fatal("placement lost the original grid")
		}
	}
}

func TestClearUsesOnlyConfirmedCanvasReceipt(t *testing.T) {
	for _, bad := range []string{`{"status":"cleared","error":"display_changed"}`, `{"status":"display_changed","status":"cleared"}`, `{"status":"cleared","finish":true}`} {
		if confirmedClear(bad) {
			t.Fatal("ambiguous clear receipt accepted")
		}
	}
	model := &scriptModel{verdict: `{"decision":"reject"}`, script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"clear"}`}},
		{{Done: true, Text: "The drawings are gone."}},
	}}
	p := NewCustom(model, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	if err := ss.SendText("Clear my drawing."); err != nil {
		t.Fatal(err)
	}
	call := waitEvent(t, ss, realtime.ToolCall)
	if call.Tool != realtime.AnnotateScreen || call.Arguments != `{"op":"clear"}` {
		t.Fatal("not a display clear")
	}
	if err := ss.RespondTool(call.CallID, `{"status":"cleared"}`); err != nil {
		t.Fatal(err)
	}
	if ev := waitEvent(t, ss, realtime.ResponseText); ev.Text != "The drawings are gone." {
		t.Fatal("wrong clear caption", ev.Text)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.reviews) != 0 || len(model.calls) != 2 || len(model.calls[1].Tools) != 0 || model.calls[1].WindowPreview != nil || len(model.calls[1].Messages) != 2 || model.calls[1].Messages[1].Content != `{"language":"en"}` {
		t.Fatal("clear caption entered the window or action path")
	}
}
