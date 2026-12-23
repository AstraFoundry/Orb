package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestAddressedSymbolValidation(t *testing.T) {
	grid := gridFromGeometry(placementBase)
	grid.symbolCount = 1
	const one = `{"row":2,"column":3,"symbol":"★","color":"red"}`
	for _, tc := range []struct {
		name, record string
		accept       bool
	}{
		{"explicit", one, true},
		{"legacy", `{"row":2,"symbols":"  ★","color":"red"}`, true},
		{"omitted column", `{"row":2,"symbol":"★","color":"red"}`, false},
		{"short row", `{"row":2,"symbols":"★","color":"red"}`, false},
		{"extra", one + "," + one, false},
		{"column", strings.Replace(one, `"column":3`, `"column":4`, 1), false},
		{"row", strings.Replace(one, `"row":2`, `"row":0`, 1), false},
		{"multiple", strings.Replace(one, "★", "★★", 1), false},
		{"empty", strings.Replace(one, "★", " ", 1), false},
		{"text", strings.Replace(one, "★", "x", 1), false},
		{"duplicate", strings.Replace(one, `"column":3`, `"column":1,"column":3`, 1), false},
		{"mixed", strings.Replace(one, `"column":3`, `"column":3,"op":"clear"`, 1), false},
		{"two forms", strings.Replace(one, `"column":3`, `"column":3,"symbols":"  ★"`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sketch := inkStream{grid: grid, detail: true, display: turnContext{detail: true, square: true}.displayStyle()}
			raw := `{"strokes":[` + tc.record + `]}`
			if sketch.finishDisplay([]llm.ToolCall{geometryCall("one", raw)}) != tc.accept {
				t.Fatal("unexpected placement")
			}
			if !tc.accept {
				return
			}
			c, ok := newObjectCatalog(sketch.contours, grid)
			if !ok || len(c.Objects) != 1 || c.Objects[0].Symbol != "★" || c.Objects[0].Row != 2 || c.Objects[0].Column != 3 {
				t.Fatal("lost editable address")
			}
		})
	}
	raw := `{"strokes":[` + one + `]}`
	sketch := inkStream{grid: grid, detail: true, display: turnContext{detail: true, square: true}.displayStyle()}
	if !sketch.compatibleDraft(raw, " "+raw) || sketch.compatibleDraft(raw, strings.Replace(raw, `"column":3`, `"column":2`, 1)) {
		t.Fatal("wrong streamed address comparison")
	}
}

func TestSymbolRepairCountsItemsAcrossRowsV2(t *testing.T) {
	const partial = `{"row":1,"symbols":"★  ","color":"red"}`
	const short = `{"row":2,"symbols":"♥","color":"blue"}`
	const empty = `{"row":2,"symbols":"   ","color":"blue"}`
	const one = `{"row":2,"column":3,"symbol":"♥","color":"blue"}`
	const legacy = `{"row":2,"symbols":"  ♥","color":"blue"}`
	for _, tc := range []struct {
		name, draft, patch string
		count              int
		preview, accept    bool
	}{
		{"regroup", empty + "," + short, legacy, 1, false, true},
		{"regroup by address", empty + "," + short, one, 1, false, true},
		{"preview", partial + "," + short, one, 2, true, true},
		{"later sibling", short + "," + partial, one, 2, false, true},
		{"overlap", partial + "," + short, `{"row":1,"column":1,"symbol":"♥","color":"blue"}`, 2, true, true},
		{"too many", empty + "," + short, partial + "," + legacy, 1, false, false},
		{"wrong count", short, legacy, 2, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			makeCall := func(body string) llm.ToolCall { return geometryCall("grid", `{"strokes":[`+body+`]}`) }
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{makeCall(tc.patch)}}}}}
			s := session{provider: &Provider{model: m}}
			g := gridFromGeometry(placementBase)
			g.symbolCount = tc.count
			p := inkStream{grid: g, detail: true, display: turnContext{detail: true, square: true}.displayStyle(), send: func(raw string) string {
				var pkt inkPacket
				if json.Unmarshal([]byte(raw), &pkt) != nil {
					t.Fatal("bad preview")
				}
				return inkAck(pkt.Ink)
			}}
			input := makeCall(tc.draft)
			if tc.preview {
				prefix := `{"strokes":[` + partial + ","
				p.accept(geometryCall(input.ID, prefix))
				p.accept(geometryCall(input.ID, strings.TrimPrefix(input.Arguments, prefix)))
				if p.seq != 1 {
					t.Fatal("missing preview")
				}
			}
			req := llm.Request{Tools: []llm.Tool{{Name: realtime.AnnotateScreen}}}
			calls, err := s.finishDrawing(t.Context(), req, &p, []llm.ToolCall{input}, true)
			if (err == nil) != tc.accept || len(m.requests()) != 1 {
				t.Fatal("unexpected repair", err, len(m.requests()))
			}
			if !tc.accept {
				return
			}
			catalog, ok := newObjectCatalog(p.contours, g)
			if !ok || len(calls) != 1 || len(catalog.Objects) != tc.count {
				t.Fatal("wrong population")
			}
			if tc.count == 2 && (catalog.Objects[0].Symbol != "★" || catalog.Objects[0].Color != "red" || catalog.Objects[0].Cell != "a2") {
				t.Fatal("changed a valid sibling")
			}
			want := "c1"
			if tc.name == "overlap" {
				want = "a2"
			}
			if o := catalog.Objects[tc.count-1]; o.Symbol != "♥" || o.Cell != want || o.Color != "blue" {
				t.Fatal("bad correction")
			}
		})
	}
}

func TestPlacementRejectionIsNotBackgroundWork(t *testing.T) {
	pick := func(choice string) []llm.Delta { return []llm.Delta{{Done: true, Text: choice}} }
	bad := []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{geometryCall("position", `{"strokes":[{"row":2,"column":12,"symbol":"♥","color":"blue"}]}`)}}}
	m := &scriptModel{script: [][]llm.Delta{
		pick(`{"mode":"ink","drawing":{"edit":"add_separate","grid":{"rows":4,"columns":5,"first":"white","alternate":"gray"},"caption":"Grid."}}`),
		pick(`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"symbol_count":1,"color":"blue","caption":"Placed!"}}`), bad, bad,
		pick(`{"mode":"interruption_feedback"}`), pick("The grid position was invalid."),
	}}
	p := NewCustom(m, &fakeEar{}, fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	if err := ss.SendText("Draw a tiled grid."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ss, realtime.ToolCall)
	if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	base := ss.(*session).canvasSnapshot().Committed
	if err := ss.SendText("Add one heart."); err != nil {
		t.Fatal(err)
	}
	if line := waitEvent(t, ss, realtime.ResponseText).Text; !strings.Contains(line, "grid") || strings.Contains(line, "Placed!") {
		t.Fatal(line)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	state, last := ss.(*session).canvasFacts()
	if state == nil || state.Committed != base || state.Pending == nil || last == nil || last.Status != "failed" || last.Reason != "placement_bounds" || len(m.requests()) != 4 {
		t.Fatal("lost placement rejection", last)
	}
	if err := ss.SendText("Why couldn't you do it?"); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	requests := m.requests()
	if len(requests) != 6 || len(requests[5].Tools) > 0 || !strings.Contains(requests[5].Messages[0].Content, rejectedPlacementContext) || strings.Contains(requests[5].Messages[0].Content, "placement_bounds") {
		t.Fatal("incorrect feedback context")
	}
}

func TestPlacementReasonsV2(t *testing.T) {
	g := gridFromGeometry(placementBase)
	g.symbolCount = 2
	const row = `{"row":1,"color":"red","symbols":"★  "}`
	for want, record := range map[string]string{
		"placement_count":  row,
		"placement_width":  `{"row":1,"color":"red","symbols":"★"}`,
		"placement_bounds": `{"row":1,"color":"red","column":4,"symbol":"★"}`,
		"placement_symbol": `{"row":1,"color":"red","column":2,"symbol":"★★"}`,
		"placement_format": `{"row":1,"color":"red","op":"clear"}`,
	} {
		stream := inkStream{display: turnContext{detail: true, square: true}.displayStyle(), grid: g, detail: true}
		if stream.finishDisplay([]llm.ToolCall{geometryCall("one", `{"strokes":[`+record+`]}`)}) || stream.rejection != want {
			t.Errorf("got %q, want %q", stream.rejection, want)
		}
	}
}

func TestSparseCellsRetainAddressThroughProjectionV2(t *testing.T) {
	grid := gridFromGeometry(placementBase)
	grid.symbolCount = 2
	const request = `{"strokes":[{"cell":"A1","symbol":"★","color":"red"},{"cell":"c1","symbol":"☂","color":"blue"}]}`
	raw := grid.placementGeometry(request)
	c, ok := newObjectCatalog(raw, grid)
	if !ok || len(c.Objects) != 2 || c.Objects[0].Cell != "a1" || c.Objects[1].Cell != "c1" || c.Objects[1].Symbol != "☂" {
		t.Fatal("address conversion", raw)
	}
	stack := grid.placementGeometry(strings.Replace(request, "c1", "A1", 1))
	over, ok := newObjectCatalog(stack, grid)
	if !ok || len(over.Objects) != 2 || over.Objects[0].Cell != "a1" || over.Objects[1].Cell != "a1" || over.Objects[0].ID == over.Objects[1].ID {
		t.Fatal("sparse stacking lost an identity")
	}
	if _, ok := grid.contours(stack, true, 0); !ok {
		t.Fatal("sparse stack rejected")
	}
	for _, bad := range []string{strings.Replace(request, "c1", "x8", 1), strings.Replace(request, `"cell":"c1"`, `"cell":"c1","row":1`, 1)} {
		if _, ok := grid.contours(grid.placementGeometry(bad), true, 0); ok {
			t.Fatal("accepted inconsistent sparse addresses")
		}
	}
}
