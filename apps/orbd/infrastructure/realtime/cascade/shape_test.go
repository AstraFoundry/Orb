package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestShapeStyleAndCommandOwnership(t *testing.T) {
	const record = `{"kind":"rect","points":[15,150,185,270],"fill":true,"color":"mint"}`
	const line = `{"kind":"line","points":[35,550,935,555],"fill":false,"color":"mint"}`
	const raw = `{"strokes":[` + record + "," + line + `]}`
	for _, tc := range []struct {
		name, color, proposal string
		ok                    bool
	}{
		{"original", "mint", raw, true},
		{"wrong color", "blue", raw, false},
		{"incomplete design", "multicolor", raw, false},
		{"mixed", "mint", strings.Replace(raw, `"kind"`, `"path":"M1 2L3 4","kind"`, 1), false},
		{"not a primitive", "mint", `{"strokes":[{"path":"M1 2L3 4","fill":false,"color":"mint"}]}`, false},
		{"unknown target", "mint", strings.Replace(raw, `"kind"`, `"id":"x","kind"`, 1), false},
		{"unknown action", "mint", strings.Replace(raw, `"kind"`, `"op":"clear","kind"`, 1), false},
		{"mixed colors", "multicolor", strings.Replace(raw, "mint", "blue", 1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			choice := turnContext{Brush: "shape", Color: tc.color, Edit: "add_separate"}
			p := (&session{}).drawingStream(t.Context(), &response{}, choice)
			if p.display.Tool != "pen" || !p.display.Square || p.display.ID == "" {
				t.Fatal("wrong host projection")
			}
			var sent int
			p.send = func(s string) string {
				sent++
				var pkt inkPacket
				if json.Unmarshal([]byte(s), &pkt) != nil {
					t.Fatal("preview packet")
				}
				return inkAck(pkt.Ink)
			}
			if tc.name == "wrong color" {
				p.previewDisplay(`{"strokes":[` + record + ",")
				if sent != 0 {
					t.Fatal("wrong color preview")
				}
			}
			call := []llm.ToolCall{geometryCall("provider", tc.proposal)}
			if p.finishDisplay(call) != tc.ok {
				t.Fatal("acceptance", p.rejection)
			}
			if tc.ok && (strings.Contains(call[0].Arguments, "kind") || strings.Contains(call[0].Arguments, "provider")) {
				t.Fatal("non-local data in host geometry")
			}
		})
	}
}

func TestShapePreviewAndCorrection(t *testing.T) {
	const prefix = `{"strokes":[{"kind":"circle","points":[200,400,125],"color":"indigo","fill":true},`
	const tail = `{"kind":"line","points":[125,100,475,100],"color":"indigo","fill":false}]}`
	const equivalent = `{"strokes":[{"points":[200,400,125],"color":"indigo","fill":true,"kind":"circle"},` + tail
	const patch = `{"strokes":[` + tail
	for _, tc := range []struct {
		name, draft, terminal string
		accepted, corrected   bool
	}{
		{"order", prefix + tail, equivalent, true, false},
		{"modified", prefix + tail, strings.Replace(equivalent, "125", "126", 1), false, false},
		{"truncated", prefix, prefix + tail, false, false},
		{"correction", prefix + strings.Replace(tail, "475", "1475", 1), prefix + strings.Replace(tail, "475", "1475", 1), true, true},
		{"mixed operation", prefix + strings.Replace(tail, `"kind"`, `"op":"clear","kind"`, 1), prefix + strings.Replace(tail, `"kind"`, `"op":"clear","kind"`, 1), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{geometryCall("patch", patch)}}}}}
			s := session{provider: &Provider{model: model}}
			c := turnContext{Brush: "shape", Color: "indigo"}
			p := s.drawingStream(t.Context(), &response{}, c)
			p.send = func(raw string) string {
				var pkt inkPacket
				if json.Unmarshal([]byte(raw), &pkt) != nil || !pkt.Ink.Square || !strings.HasPrefix(pkt.Ink.Path, "indigo!:") {
					t.Fatal("lost filled preview")
				}
				return inkAck(pkt.Ink)
			}
			p.accept(geometryCall("id", prefix))
			if p.seq != 1 {
				t.Fatal("no preview")
			}
			p.accept(geometryCall("id", strings.TrimPrefix(tc.draft, prefix)))
			req := llm.Request{Tools: []llm.Tool{llm.Tool(c.displayTool(realtime.Tool{Name: realtime.AnnotateScreen}))}}
			calls, err := s.finishDrawing(t.Context(), req, p, []llm.ToolCall{geometryCall("id", tc.terminal)}, true)
			if (err == nil) != tc.accepted || p.repairAttempted != tc.corrected || len(model.requests()) != map[bool]int{true: 1, false: 0}[tc.corrected] {
				t.Fatal(err, "unexpected correction")
			}
			if !tc.accepted {
				return
			}
			var pkt inkPacket
			if len(calls) != 1 || json.Unmarshal([]byte(calls[0].Arguments), &pkt) != nil || pkt.Ink.Seq != 1 || pkt.Ink.ID != p.display.ID {
				t.Fatal("lost staged ID")
			}
			next, _, err := p.scene.Apply(pkt.Ink)
			if err != nil || len(next.Marks) != 1 || !next.Marks[0].Square || !slices.Equal(p.palette, []string{"indigo"}) {
				t.Fatal("lost projection", err)
			}
		})
	}
}

func TestGridMemberOwnershipAcrossLayers(t *testing.T) {
	s := new(session)
	set := func(key string, plan *canvasPlan, raw string) {
		r := &response{drawing: plan, nextInk: key, contours: raw}
		s.recordCanvas(r, readyAck(key, 0))
	}
	set("base", &canvasPlan{square: true, Color: "multicolor"}, placementBase)
	base := s.canvas.Committed
	set("symbol", &canvasPlan{square: true, baseLayer: 1, placement: base}, `{"strokes":[{"row":2,"symbols":" ★ ","color":"red"}]}`)
	set("shape", &canvasPlan{square: true, baseLayer: 1, placement: base}, `{"strokes":[{"kind":"rect","points":[200,200,800,800],"fill":true,"cells":["3,1"],"color":"green"}]}`)
	other := strings.Replace(placementBase, "800 100", "780 100", 1)
	set("other", &canvasPlan{square: true, baseLayer: 1, placement: &canvasPlan{square: true, contours: other}}, `{"strokes":[{"row":1,"symbols":"♥  ","color":"teal"}]}`)
	r := &response{}
	s.active = r
	c := s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "add_detail", Layer: 1, SymbolCount: 1}, "Add a mark.")
	if c.grid == nil || len(c.grid.occupied) != 2 || c.grid.occupied["2,2"].Symbol != "★" || c.grid.occupied["3,1"].Kind != "rect" {
		t.Fatal("wrong retained positions", c.grid)
	}
	for _, tc := range []struct {
		record       string
		shape, valid bool
	}{
		{`{"row":2,"column":2,"symbol":"▲","color":"red"}`, false, false},
		{`{"row":1,"column":3,"symbol":"▲","color":"red"}`, false, false},
		{`{"row":1,"column":1,"symbol":"▲","color":"red"}`, false, true},
		{`{"kind":"circle","points":[500,500,120],"cells":["2,2"],"color":"blue","fill":true}`, true, false},
		{`{"kind":"circle","points":[500,500,120],"cells":["1,2"],"color":"blue","fill":true}`, true, true},
	} {
		choice := c
		if tc.shape {
			g := *c.grid
			g.symbolCount = 0
			choice.grid = &g
			choice.Brush = "shape"
		}
		p := s.drawingStream(t.Context(), r, choice)
		raw := `{"strokes":[` + tc.record + `]}`
		calls := []llm.ToolCall{geometryCall("provider", raw)}
		req := llm.Request{Tools: []llm.Tool{llm.Tool(choice.displayTool(realtime.Tool{Name: realtime.AnnotateScreen}))}}
		_, err := s.finishDrawing(t.Context(), req, p, calls, true)
		if (err == nil) != tc.valid || !tc.valid && p.rejection != "placement_occupied" || p.repairAttempted || p.attempted {
			t.Fatal("wrong reserved position handling", tc.record, err)
		}
	}
	r = &response{}
	s.active = r
	edit := s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "edit_object", Layer: 2}, "Move one member.")
	if edit.grid == nil || len(edit.grid.occupied) != 1 || edit.grid.occupied["3,1"].Kind != "rect" {
		t.Fatal("bound the target against itself")
	}
	if r.previous == nil || r.previous.objects == nil {
		t.Fatal("lost editable symbol")
	}
	_, raw, ok := r.previous.objects.apply(objectDelta{ID: 1, Column: 3, Row: 1})
	if !ok {
		t.Fatal("expected a locally valid proposal")
	}
	p := s.drawingStream(t.Context(), r, edit)
	if p.finishDisplay([]llm.ToolCall{geometryCall("edit", raw)}) || p.rejection != "placement_occupied" {
		t.Fatal("moved onto another layer")
	}
	if len(s.canvas.Layers) != 4 || s.canvas.Layers[1].plan.objects.Objects[0].Column != 2 {
		t.Fatal("changed the confirmed scene")
	}
}

func TestReviewUsesOnlyConfirmedPaint(t *testing.T) {
	const raw = `{"strokes":[{"kind":"rect","points":[15,150,185,270],"fill":true,"color":"mint"}]}`
	for _, receipt := range []string{readyAck("local", 0), readyAck("wrong", 0)} {
		model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"decision":"withhold"}`}}}}
		s := session{provider: &Provider{model: model}}
		p := s.drawingStream(t.Context(), &response{}, turnContext{Brush: "shape"})
		p.display.ID = "local"
		if !p.finishDisplay([]llm.ToolCall{geometryCall("provider", raw)}) {
			t.Fatal("invalid drawing")
		}
		r := &response{drawing: &canvasPlan{Request: "private request", Design: "private description", brush: "shape"}}
		s.dispatchDrawing(r, "call", p)
		s.acceptCanvasReceipt(r, "call", receipt)
		if released, err := s.reviewDraft(t.Context(), "Can you do that?", "I will change it."); err != nil || released {
			t.Fatal("review bypass", err)
		}
		msg := model.requests()[0].Messages[1].Content
		if strings.Contains(msg, "private") || strings.Contains(msg, "points") || strings.Contains(msg, "local") || strings.Contains(msg, `"last_confirmed_ink_colors":["mint"]`) != (receipt == readyAck("local", 0)) {
			t.Fatal("unsafe or missing evidence", msg)
		}
	}
}

func TestGridCommandRequiresGeometryAndBoundAddresses(t *testing.T) {
	const layout = `{"rows":4,"columns":6,"lines":true,"first":"white","alternate":"gray"}`
	c, err := decodeContext([]byte(`{"mode":"ink","drawing":{"brush":"grid","edit":"add_separate","color":"black"}}`))
	if err != nil || c.Color != "multicolor" || c.Layout != nil || c.displayStyle().Tool != "pen" || !c.squareGrid() {
		t.Fatal("invalid grid selection", c, err)
	}
	for _, args := range []string{layout, strings.Replace(layout, "white", "gray", 1), strings.Replace(layout, `"rows":4`, `"rows":4,"rows":6`, 1), strings.Replace(layout, `"rows":4`, `"op":"clear"`, 1)} {
		model := &scriptModel{script: [][]llm.Delta{{{Text: args, Done: true}}}}
		s := &session{provider: &Provider{model: model}}
		next, err := s.planGrid(t.Context(), &canvasPlan{Edit: c.Edit, brush: c.Brush, Design: "orthogonal plot"})
		if (err == nil) != (args == layout) || len(model.requests()) != 1 {
			t.Fatal("grid validation", args, err)
		}
		req := model.requests()[0]
		if len(req.Tools) != 1 || req.Tools[0].Name != "plan_grid" || req.WindowPreview != nil {
			t.Fatal("wrong planning scope")
		}
		if err != nil {
			continue
		}
		g := gridFromGeometry(next.geometry())
		if g == nil || g.rows != 4 || g.columns != 6 || !g.lines {
			t.Fatal("lost grid frame")
		}
		choice := turnContext{Edit: "add_detail", Brush: "shape", Color: "blue", detail: true, square: true, grid: g}
		tool := choice.displayTool(realtime.Tool{})
		stroke := tool.Parameters["properties"].(map[string]any)["strokes"].(map[string]any)["items"].(map[string]any)
		if !slices.Contains(stroke["required"].([]string), "cells") {
			t.Fatal("ambiguous address")
		}
		p := s.drawingStream(t.Context(), &response{}, choice)
		const mark = `{"strokes":[{"kind":"circle","color":"blue","fill":true,"points":[500,500,75]}]}`
		if p.finishDisplay([]llm.ToolCall{geometryCall("absolute", mark)}) {
			t.Fatal("accepted a point without a grid address")
		}
	}
	for _, bad := range []string{
		`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"brush":"grid"}}`,
		`{"mode":"ink","drawing":{"edit":"add_separate","brush":"grid","color":"invalid"}}`,
		`{"mode":"clear","brush":"grid"}`,
	} {
		if _, err := decodeContext([]byte(bad)); err == nil {
			t.Fatal("invalid selection accepted", bad)
		}
	}
}

func TestSquareUsesOneSide(t *testing.T) {
	got := primitiveSamples(t, "square", []int{630, 40, 370}, true)
	want := primitiveSamples(t, "rect", []int{630, 40, 1000, 410}, true)
	if !slices.Equal(got, want) {
		t.Fatal("unequal sides", got)
	}
	for _, invalid := range [][]int{{0, 0, 0}, {630, 40, 371}, {80, 780, 221}, {125, 140, 300, 301}} {
		if _, ok := primitivePath("square", invalid, false); ok {
			t.Fatal("invalid square", invalid)
		}
	}
}

func TestIdenticalOutlineDoesNotRetireShape(t *testing.T) {
	for _, tc := range []struct {
		path    string
		changed bool
	}{{"M 45 95 L 755 95", false}, {"M45 95L755 95", false}, {"M45 95L755 96", true}} {
		model := &scriptModel{script: [][]llm.Delta{{{Text: `{"id":1,"path":"` + tc.path + `"}`, Done: true}}}}
		s := &session{provider: &Provider{model: model}}
		c := turnContext{Brush: "shape", Edit: "add_separate", Color: "blue"}
		first := s.drawingStream(t.Context(), &response{}, c)
		const raw = `{"strokes":[{"kind":"line","points":[45,95,755,95],"color":"blue","fill":false}]}`
		if !first.finishDisplay([]llm.ToolCall{geometryCall("initial", raw)}) {
			t.Fatal("reject initial")
		}
		r := &response{drawing: &canvasPlan{brush: c.Brush, Color: c.Color, square: true}}
		s.dispatchDrawing(r, "first", first)
		s.acceptCanvasReceipt(r, "first", readyAck(first.display.ID, 0))
		edit := &response{}
		s.active = edit
		c = s.prepareCanvas(edit, turnContext{Mode: "ink", Edit: "edit_object", Layer: 1}, "Change the line.")
		if edit.previous == nil || edit.previous.objects == nil {
			t.Fatal("no object")
		}
		reply, next, _, err := s.patchObject(t.Context(), edit, s.drawingStream(t.Context(), edit, c), nil)
		if err != nil || (next != nil) != tc.changed || (len(reply.ToolCalls) == 1) != tc.changed || s.canvas.Committed.objects.Objects[0].Kind != "line" {
			t.Fatal("wrong edit outcome", tc, err)
		}
	}
}
