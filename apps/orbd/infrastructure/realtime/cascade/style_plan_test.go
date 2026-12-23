package cascade

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestStyleCommandAndConfirmedFeedback(t *testing.T) {
	const grid = `{"rows":8,"columns":8,"first":"white","alternate":"black"}`
	m := &scriptModel{reportScript: [][]llm.Delta{
		{{Done: true, Text: "Ready."}}, {{Done: true, Text: "Mint and teal."}}, {{Done: true, Text: "Brown and orange."}},
	}, script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_separate","design":"checkerboard","brush":"grid","caption":"Ready."}}`}},
		{{Done: true, Text: grid}},
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"replace_latest","brush":"grid","caption":"Unverified.","grid":{"rows":8,"columns":8,"first":"mint","alternate":"teal"}}}`}},
		{{Done: true, Text: `{"mode":"conversation"}`}}, {{Done: true, Text: "I'm here."}}, {{Done: true, Text: `{"decision":"release"}`}},
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"recolor","layer":1,"color":"brown","caption":"Unverified."}}`}},
		{{Done: true, Text: `{"changes":[{"from":"mint","to":"brown"},{"from":"teal","to":"brown"}]}`}},
		{{Done: true, Text: `{"first":"brown","alternate":"orange"}`}},
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"recolor","layer":1,"caption":"Unverified."}}`}},
		{{Done: true, Text: `{"changes":[{"from":"brown","to":"purple"}]}`}},
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	s := ss.(*session)
	var key string
	var saved *canvasPlan
	for i, turn := range []struct {
		request, reply string
		colors         []string
	}{
		{"Draw a regular checkerboard.", "Ready.", []string{"white", "black"}},
		{"Pick a more comfortable palette.", "Mint and teal.", []string{"mint", "teal"}},
		{"Are you there?", "I'm here.", nil},
		{"Make it brown.", "Brown and orange.", []string{"brown", "orange"}},
		{"Make just the brown purple.", "", []string{"brown", "orange"}},
	} {
		if err := ss.SendText(turn.request); err != nil {
			t.Fatal(err)
		}
		if turn.colors != nil {
			ev := waitEvent(t, ss, realtime.ToolCall)
			var packet inkPacket
			if ev.Tool != realtime.AnnotateScreen || ev.PriorInk != key || json.Unmarshal([]byte(ev.Arguments), &packet) != nil || packet.Ink.ID == key || packet.Ink.Phase != "ready" {
				t.Fatal("unexpected replacement", i)
			}
			st, _ := s.canvasFacts()
			if !st.Uncertain || st.Committed != saved {
				t.Fatal("published before matching receipt", i)
			}
			key = packet.Ink.ID
			ack := readyFor(t, ev)
			if i == 4 {
				ack = readyAck(key, packet.Ink.Seq+1)
			}
			if err := ss.RespondTool(ev.CallID, ack); err != nil {
				t.Fatal(err)
			}
		}
		line := waitEvent(t, ss, realtime.ResponseText).Text
		waitEvent(t, ss, realtime.ResponseDone)
		st, last := s.canvasFacts()
		if line == "" || line == "Unverified." || turn.reply != "" && line != turn.reply || len(st.Layers) != 1 || st.Layers[0].Design != "checkerboard" || st.Uncertain != (i == 4) {
			t.Fatal("unexpected publication", i, line, last)
		}
		if turn.colors != nil && !slices.Equal(st.Layers[0].Colors, turn.colors) {
			t.Fatal("wrong palette", i, st.Layers[0].Colors)
		}
		if (i == 2 || i == 4) && st.Committed != saved {
			t.Fatal("aside or wrong receipt changed canvas")
		}
		if i == 3 && (!slices.Equal(saved.styleColors(), []string{"mint", "teal"}) || !st.Committed.layout.valid()) {
			t.Fatal("mutated prior version")
		}
		saved = st.Committed
		for _, req := range m.requests() {
			for _, msg := range req.Messages {
				if strings.Contains(msg.Content, key) || strings.Contains(msg.Content, "Unverified.") {
					t.Fatal("private key or speculative caption leaked")
				}
			}
		}
	}
	req := m.requests()
	if len(req) != 11 || len(m.reports) != 3 || req[7].Tools[0].Name != "edit_palette" || req[8].Tools[0].Name != "plan_grid_colors" || len(m.reports[2].Tools) != 0 || !strings.Contains(m.reports[2].Messages[1].Content, `"applied_palette":["brown","orange"]`) || !strings.Contains(req[10].Messages[1].Content, `"editable_colors":["brown","orange"]`) {
		t.Fatal("wrong scope or paint evidence", len(req))
	}
}

func TestStyleProposalBoundary(t *testing.T) {
	for _, raw := range []string{
		`{"changes":[{"from":"mint","to":"red","to":"pink"}]}`,
		`{"changes":[{"from":"mint","to":"red"},{"from":"mint","to":"pink"}]}`,
		`{"changes":[{"from":"mint","to":"red","id":2}]}`,
		`{"changes":[{"from":"mint","to":"red"}],"layer":1}`,
		`{"changes":[{"from":"mint","to":"red"}],"changes":[]}`,
		`{"changes":[{"from":"mint","to":"red"}],"op":"clear"}`,
		`{"changes":[{"from":"mint","to":"red","points":[]}]}`,
		`{"changes":[null]}`, `{"changes":[]}`,
	} {
		if _, ok := decodePalette([]byte(raw)); ok {
			t.Error("accepted", raw)
		}
	}
	g := gridLayout{Rows: 5, Columns: 6, Lines: true, First: "gray", Alternate: "orange", DotInset: 1}
	p := &canvasPlan{layout: &g, contours: g.geometry(), square: true}
	for _, field := range []string{"rows", "dots", "pattern", "uncertain", "multiple"} {
		proposed := g
		proposed.First = "mint"
		s := new(session)
		s.recordCanvas(&response{nextInk: "a", drawing: p, contours: p.contours}, readyAck("a", 0))
		switch field {
		case "rows":
			proposed.Rows++
		case "dots":
			proposed.DotInset = 0
		case "pattern":
			proposed.Lines = false
			proposed.DotInset = 0
		case "uncertain":
			s.canvas.Uncertain = true
		case "multiple":
			s.recordCanvas(&response{nextInk: "b", drawing: p, contours: p.contours}, readyAck("b", 0))
		}
		r := new(response)
		s.active = r
		choice := turnContext{Mode: "ink", Edit: "recolor", Layer: 1, Layout: &proposed}
		if field == "multiple" {
			choice.Edit, choice.Layer = "replace_latest", 0
		}
		c := s.prepareCanvas(r, choice, "revise")
		if c.Mode == "ink" || r.priorInk != "" || s.canvas.Pending != nil {
			t.Error("unsafe revision", field)
		}
	}
}

func TestStyleRetryAndRebind(t *testing.T) {
	g := gridLayout{Rows: 3, Columns: 4, First: "gray", Alternate: "orange"}
	m := &scriptModel{script: [][]llm.Delta{
		{{Err: errors.New("offline")}},
		{{Done: true, Text: `{"changes":[{"from":"orange","to":"mint"}]}`}},
	}}
	s := &session{provider: &Provider{model: m}}
	parent := &canvasPlan{layout: &g, brush: "grid", square: true, Color: "multicolor"}
	s.recordCanvas(&response{nextInk: "base", drawing: parent, contours: g.geometry()}, readyAck("base", 0))
	child := &canvasPlan{baseLayer: 1, placement: s.canvas.Committed, square: true, Color: "blue"}
	s.recordCanvas(&response{nextInk: "child", drawing: child, contours: `{"strokes":[{"kind":"circle","color":"blue","fill":true,"span_percent":55,"cells":["1,1"]}]}`}, readyAck("child", 0))
	old := s.canvas.Layers
	r := new(response)
	s.active = r
	c := s.prepareCanvas(r, turnContext{Mode: "ink", Edit: "recolor", Layer: 1, Color: "mint"}, "Change the orange tiles to mint.")
	_, reason := s.patchStyle(t.Context(), r, s.drawingStream(t.Context(), r, c), nil)
	if reason != "style_generation" {
		t.Fatal(reason)
	}
	s.interruptDrawing(r)
	next := new(response)
	s.active = next
	choice := s.prepareCanvas(next, turnContext{Mode: "ink", Edit: "resume"}, "Continue.")
	sk := s.drawingStream(t.Context(), next, choice)
	_, reason = s.patchStyle(t.Context(), next, sk, nil)
	if reason != "" || next.priorInk != "base" || next.drawing.Request != r.drawing.Request {
		t.Fatal("lost interrupted style", reason)
	}
	s.dispatchDrawing(next, "call", sk)
	s.acceptCanvasReceipt(next, "wrong", readyAck(next.nextInk, 0))
	if s.canvas.Layers[1].plan != old[1].plan {
		t.Fatal("premature rebind")
	}
	s.recordCanvas(next, attestedAck(next.nextInk, 0, sk.projection))
	updated := s.canvas.Layers[1]
	if updated.On != 1 || updated.key != "child" || updated.plan == old[1].plan || updated.plan.contours != old[1].plan.contours || updated.plan.objects == nil || !updated.plan.placement.sameFrame(s.canvas.Committed) || updated.plan.objects.grid.colors[1] != "mint" || old[1].plan.objects.grid.colors[1] != "orange" {
		t.Fatal("wrong child rebind")
	}
}

func TestStyleOrderAndNoActionFollowup(t *testing.T) {
	p := canvasPlan{contours: `{"strokes":[{"color":"white","path":"M 1 2 L 3 4","bands":["orange","purple","orange"],"horizontal":true},{"color":"green","fill":false,"path":"M 4 5 L 6 7"}]}`}
	req := p.styleRequest(&canvasPlan{Request: "Swap the bands."}, nil)
	view := req.Messages[1].Content
	if !strings.Contains(view, `"paint_order":[{"role":"bands_top_to_bottom","colors":["orange","purple","orange"]},{"role":"stroke","colors":["green"]}]`) || strings.Contains(view, "white") || strings.Contains(view, "M 1 2") {
		t.Fatal("lost order or exposed private geometry", view)
	}

	ss, m := openFeedbackGrid(t,
		[]llm.Delta{{Done: true, Text: `{"mode":"conversation"}`}},
		[]llm.Delta{{Done: true, Text: "Light brown and dark brown."}},
		[]llm.Delta{{Done: true, Text: `{"decision":"withhold"}`}},
		[]llm.Delta{{Done: true, Text: "Did you mean both sets of tiles?"}},
		[]llm.Delta{{Done: true, Text: `{"decision":"release"}`}},
	)
	before := ss.canvasSnapshot()
	if err := ss.SendText("All like that."); err != nil {
		t.Fatal(err)
	}
	if line := waitEvent(t, ss, realtime.ResponseText).Text; line != "Did you mean both sets of tiles?" {
		t.Fatal("unconfirmed palette was spoken", line)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	if ss.canvasSnapshot().Committed != before.Committed || len(m.requests()) != 6 || !strings.Contains(m.requests()[3].Messages[1].Content, "last_confirmed_ink_colors") {
		t.Fatal("missing evidence or changed picture")
	}
}

func TestStyleExclusionsBindTheResult(t *testing.T) {
	const selection = `{"mode":"ink","drawing":{"edit":"recolor","layer":1,"remove_colors":["orange","purple"]}}`
	choice, err := decodeContext([]byte(selection))
	if err != nil || !slices.Equal(choice.Excluded, []string{"orange", "purple"}) {
		t.Fatal("missing exclusions", err)
	}
	for _, bad := range []string{
		strings.Replace(selection, "purple", "orange", 1),
		strings.Replace(selection, "purple", "ultraviolet", 1),
		strings.Replace(selection, `"layer":1`, `"layer":1,"color":"orange"`, 1),
		strings.Replace(selection, "recolor", "add_detail", 1),
	} {
		if _, err := decodeContext([]byte(bad)); err == nil {
			t.Error("accepted conflicting exclusion", bad)
		}
	}

	const partial = `{"changes":[{"from":"orange","to":"teal"}]}`
	for _, trial := range []struct {
		retry string
		valid bool
	}{
		{partial, false},
		{`{"changes":[{"from":"orange","to":"purple"},{"from":"purple","to":"gray"}]}`, false},
		{`{"changes":[{"from":"orange","to":"teal"},{"from":"purple","to":"mint"}]}`, true},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: partial}}, {{Done: true, Text: trial.retry}}}}
		g := gridLayout{Rows: 2, Columns: 6, First: "orange", Alternate: "purple"}
		s := &session{provider: &Provider{model: m}}
		s.recordCanvas(&response{nextInk: "base", drawing: &canvasPlan{layout: &g, brush: "grid", Color: "multicolor", square: true}, contours: g.geometry()}, readyAck("base", 0))
		r := new(response)
		s.active = r
		s.prepareCanvas(r, choice, "Choose different colors without either current color.")
		next := new(response)
		s.active = next
		c := s.prepareCanvas(next, turnContext{Mode: "ink", Edit: "resume"}, "continue")
		sk := s.drawingStream(t.Context(), next, c)
		reply, reason := s.patchStyle(t.Context(), next, sk, nil)
		if !sk.repairAttempted || !slices.Equal(c.Excluded, choice.Excluded) || len(m.requests()) != 2 || s.canvas.Committed.contours != g.geometry() {
			t.Fatal("repair lost scope or changed the canvas")
		}
		for _, req := range m.requests() {
			if len(req.Tools) != 1 || req.Tools[0].Name != "edit_palette" {
				t.Fatal("repair expanded authority")
			}
			var schema struct {
				Properties struct {
					Changes struct {
						Items struct {
							Properties struct{ To struct{ Enum []string } }
						}
					}
				}
			}
			raw, _ := json.Marshal(req.Tools[0].Parameters)
			if json.Unmarshal(raw, &schema) != nil {
				t.Fatal("invalid schema")
			}
			allowed := schema.Properties.Changes.Items.Properties.To.Enum
			if len(allowed) == 0 || slices.Contains(allowed, "orange") || slices.Contains(allowed, "purple") {
				t.Fatal("advertised excluded destination")
			}
		}
		if trial.valid {
			if reason != "" || len(reply.ToolCalls) != 1 || !slices.Equal(sk.restyled.styleColors(), []string{"teal", "mint"}) {
				t.Fatal("valid correction rejected", reason)
			}
		} else if reason != "unresolved_style" || len(reply.ToolCalls) != 0 || sk.restyled != nil {
			t.Fatal("retained forbidden paint")
		}
	}
}

func TestStyleKeepAndRemoveAreIndependent(t *testing.T) {
	const selection = `{"mode":"ink","drawing":{"edit":"recolor","layer":1,"keep_colors":["orange"],"remove_colors":["teal"],"color":"purple"}}`
	c, err := decodeContext([]byte(selection))
	if err != nil || !slices.Equal(c.Kept, []string{"orange"}) || !slices.Equal(c.Excluded, []string{"teal"}) {
		t.Fatal("lost style constraints", err)
	}
	if _, err := decodeContext([]byte(strings.Replace(selection, "teal", "orange", 1))); err == nil {
		t.Fatal("accepted conflicting style constraints")
	}
	const raw = `{"strokes":[{"kind":"circle","color":"teal","points":[500,500,290],"fill":true},{"kind":"polygon","color":"orange","points":[500,380,400,590,600,590],"fill":true}]}`
	const wrong = `{"changes":[{"from":"teal","to":"purple"},{"from":"orange","to":"red"}]}`
	for _, valid := range []bool{true, false} {
		final := wrong
		if valid {
			final = `{"changes":[{"from":"teal","to":"purple"}]}`
		}
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: wrong}}, {{Done: true, Text: final}}}}
		s := &session{provider: &Provider{model: m}}
		s.recordCanvas(&response{nextInk: "base", drawing: &canvasPlan{brush: "shape", Color: "multicolor", square: true}, contours: raw}, readyAck("base", 0))
		r := new(response)
		s.active = r
		choice := s.prepareCanvas(r, c, "Replace teal with purple. Do not change orange.")
		sk := s.drawingStream(t.Context(), r, choice)
		reply, reason := s.patchStyle(t.Context(), r, sk, nil)
		if s.canvas.Committed.contours != raw || len(m.requests()) != 2 || !sk.repairAttempted {
			t.Fatal("unbounded or mutating proposal")
		}
		if valid {
			if reason != "" || len(reply.ToolCalls) != 1 || !slices.Equal(sk.restyled.styleColors(), []string{"purple", "orange"}) {
				t.Fatal("wrong paint", reason)
			}
		} else if reason != "unresolved_style" || len(reply.ToolCalls) != 0 || sk.attempted {
			t.Fatal("overwrote protected paint")
		}
	}
}

func TestStyleUniformLayersDoNotOfferPaletteSets(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"recolor","layer":2,"color":"orange","keep_colors":["blue"]}}`}},
		{{Done: true, Text: `{"mode":"conversation"}`}},
	}}
	s := &session{provider: &Provider{model: model}}
	for _, name := range []string{"blue", "green"} {
		s.recordCanvas(&response{nextInk: name + "-id", drawing: &canvasPlan{brush: "pen", Color: name}, contours: `{"points":["15,20","55,40"]}`}, readyAck(name+"-id", 0))
	}
	r := new(response)
	s.active = r
	history := []llm.Message{{Role: "system"}, {Role: "user", Content: "Keep the first line blue and turn the second orange."}}
	c, err := s.selectTurn(t.Context(), history, r)
	if err != nil {
		t.Fatal(err)
	}
	choice := s.prepareCanvas(r, c, history[1].Content)
	sk := s.drawingStream(t.Context(), r, choice)
	_, reason := s.patchStyle(t.Context(), r, sk, nil)
	if reason != "" || sk.display.Color != "orange" || r.priorInk != "green-id" || s.canvas.Layers[0].plan.Color != "blue" {
		t.Fatal("protected separate layer prevented an isolated change", reason)
	}
	g := gridLayout{Rows: 3, Columns: 4, First: "blue", Alternate: "red"}
	s.recordCanvas(&response{nextInk: "mixed", drawing: &canvasPlan{layout: &g, Color: "multicolor", square: true, brush: "grid"}, contours: g.geometry()}, readyAck("mixed", 0))
	if _, err := s.selectTurn(t.Context(), history, r); err != nil {
		t.Fatal(err)
	}
	for i, req := range model.requests() {
		raw, _ := json.Marshal(req.Tools[0].Parameters)
		for _, field := range []string{"keep_colors", "remove_colors"} {
			if strings.Contains(string(raw), field) != (i == 1) {
				t.Fatal("wrong palette schema", i, field)
			}
		}
	}
}
