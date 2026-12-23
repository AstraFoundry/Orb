package cascade

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestObjectAddressEvidence(t *testing.T) {
	c, ok := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	if !ok {
		t.Fatal("no catalog")
	}
	for _, tt := range []struct {
		request, proposal string
		want              int
	}{
		{"Move it to the corner", `{"source_cell":"b1","id":4,"cell":"b2"}`, 4},
		{"Move it to the corner", `{"source_cell":"b1","id":2,"cell":"b2"}`, 0},
		{"Move it to the corner", `{"source_cell":"b1","id":4,"cell":"b2","delete":true}`, 0},
		{"Move B1 to b2", `{"source_cell":"B1","cell":"b2"}`, 4},
		{"Move B1 to b2", `{"id":4,"cell":"b2"}`, 4},
		{"Move B1 to b2", `{"id":3,"cell":"b2"}`, 0},
		{"Move B1 to b2", `{"id":4,"column":3,"row":1}`, 0},
		{"Move B1 to b2", `{"source_cell":"b1","id":2,"cell":"b2"}`, 0},
		{"Move B1 to b2", `{"source_cell":"b1","cell":"c1"}`, 0},
		{"Move B1 to b2", `{"source_cell":"b1","cell":"b2","cell":"c1"}`, 0},
		{"Move AB1 to b2", `{"source_cell":"b1","cell":"b2"}`, 0},
		{"Move a2 beside C2", `{"id":1,"to_id":2,"relation":"left"}`, 1},
		{"Move a2 beside C2", `{"id":1,"to_id":4,"relation":"left"}`, 0},
		{"Remove the top right", `{"id":2,"delete":true,"prior_ink":"other"}`, 0},
	} {
		if tt.want == 0 {
			requireRejectedEdit(t, objectTask{catalog: c, plan: &canvasPlan{Request: tt.request}}, tt.proposal)
			continue
		}
		d, ok := c.decodeCorrection([]byte(tt.proposal), nil)
		if ok != (tt.want > 0) || d.ID != tt.want {
			t.Errorf("request %q, proposal %s returned %v", tt.request, tt.proposal, d)
		}
	}
}

func TestObjectGridPopulationContractV2(t *testing.T) {
	c, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"symbol_count":4,"brush":"text","color":"multicolor"}}`))
	if err != nil || c.Brush != "pen" || c.SymbolCount != 4 {
		t.Fatal(c, err)
	}
	s := &session{provider: new(Provider)}
	s.recordCanvas(&response{nextInk: "base", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("base", 0))
	r := new(response)
	s.active = r
	c = s.prepareCanvas(r, c, "populate")
	if c.grid == nil || c.grid.symbolCount != 4 {
		t.Fatal("lost placement count")
	}
	if _, ok := c.grid.contours(iconLayout, true, 0); !ok {
		t.Fatal("valid population rejected")
	}
	// The same population can be distributed across fewer addresses.
	const stack = `{"strokes":[{"row":1,"color":"purple","symbols":"♥♥♥"},{"row":1,"color":"blue","symbols":"☁  "}]}`
	if points := projectedObjects(t, c.grid, stack); len(points) != 8 || points[6].Glyph != "☁" || points[0].X != points[6].X || points[0].Y != points[6].Y {
		t.Fatal("incorrect layered population", points)
	}
	for _, raw := range []string{
		`{"strokes":[{"row":1,"color":"purple","symbols":"♥♥♥"}]}`,
		`{"strokes":[{"row":1,"color":"purple","symbols":"♥♥♥"},{"row":1,"color":"blue","symbols":"☁☁ "}]}`,
		`{"strokes":[{"path":"M 1 2 L 100 100","fill":false,"color":"blue"}]}`,
	} {
		if _, ok := c.grid.contours(raw, true, 0); ok {
			t.Fatalf("accepted wrong layout: %s", raw)
		}
	}
}

func TestObjectPendingResumeAndLateReceipt(t *testing.T) {
	s := &session{provider: new(Provider)}
	s.recordCanvas(&response{nextInk: "grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("grid", 0))
	s.recordCanvas(&response{nextInk: "parts", contours: iconLayout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed, Design: "weather"}}, readyAck("parts", 0))
	original := s.canvas.Committed
	prepare := func(c turnContext, text string) (*response, turnContext) {
		r := new(response)
		s.active = r
		return r, s.prepareCanvas(r, c, text)
	}
	edit := turnContext{Mode: "ink", Edit: "edit_object", Layer: 2}
	first, _ := prepare(edit, "Move B1 to B2")
	prepare(turnContext{Mode: "conversation"}, "side question")
	resumed, choice := prepare(turnContext{Mode: "ink", Edit: "resume"}, "continue")
	if choice.Edit != "edit_object" || resumed.drawing.Request != "Move B1 to B2" || resumed.drawing == first.drawing || resumed.priorInk != "parts" || resumed.previous != original {
		t.Fatal("resume lost the requested delta or reused mutable state")
	}
	s.canvas.Pending = nil
	s.canvas.Uncertain = true
	resumed.canvasCall = "dispatched"
	resumed.outputs = map[string]chan string{"dispatched": make(chan string)}
	s.canvas.interruptRevision(resumed)
	if _, c := prepare(turnContext{Mode: "ink", Edit: "resume"}, "continue"); c.Mode == "ink" {
		t.Fatal("an uncertain edit cannot be resumed")
	}
	if err := s.RespondTool("dispatched", `{"status":"ink_ready","finish":true}`); err == nil {
		t.Fatal("accepted a late receipt")
	}
	fix, c := prepare(edit, "Move B1 to C1 instead")
	if c.Edit != "edit_object" || fix.priorInk != "parts" || fix.previous != original {
		t.Fatal("could not correct against last confirmed version")
	}
	s.acceptCanvasReceipt(fix, "", `{"error":"display_changed"}`)
	if s.canvasSnapshot() != nil {
		t.Fatal("stale surface preserved the object catalog")
	}
}

func TestObjectIdentityAcrossSessions(t *testing.T) {
	call := func(name, args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: name, ID: "proposal", Arguments: args}}}}
	}
	choose := func(body string) []llm.Delta {
		return call("select_context", `{"mode":"ink","drawing":{`+body+`,"caption":"Done."}}`)
	}
	edit := choose(`"edit":"edit_object","layer":2`)
	model := &scriptModel{script: [][]llm.Delta{
		choose(`"edit":"add_separate","color":"multicolor"`), call(realtime.AnnotateScreen, placementBase),
		choose(`"edit":"add_detail","layer":1,"symbol_count":4`), call(realtime.AnnotateScreen, iconLayout),
		edit, call("edit_object", `{"id":2,"delete":true}`),
		edit, call("edit_object", `{"source_cell":"b1","cell":"b2"}`),
		edit, call("edit_object", `{"id":4,"color":"green"}`),
	}}
	shared := new(DesktopContinuation)
	ear := new(fakeEar)
	var previous string
	for i, request := range []string{"Make a grid", "Place four icons", "Remove the heart", "Move B1 to B2", "Make that green"} {
		p := NewCustom(model, ear, fakeSpeech{})
		p.Continuation = shared
		typed := i%2 == 0
		ss, err := p.Open(t.Context(), realtime.Config{TextOnly: typed, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		t.Cleanup(func() { ss.Close() })
		if typed {
			if err := ss.SendText(request); err != nil {
				t.Fatal(err)
			}
		} else {
			ear.latest().events <- application.HearingEvent{Kind: application.SpeechFinal, Text: request}
		}
		ev := waitEvent(t, ss, realtime.ToolCall)
		var packet inkPacket
		if json.Unmarshal([]byte(ev.Arguments), &packet) != nil || packet.Ink.ID == "" || i > 1 && ev.PriorInk != previous {
			t.Fatalf("wrong binding at turn %d", i)
		}
		if i > 1 {
			reqs := model.requests()
			last := reqs[len(reqs)-1]
			payload := last.Messages[1].Content
			if last.Tools[0].Name != "edit_object" || strings.Contains(payload, previous) || strings.Contains(payload, "base_geometry") || i == 4 && !strings.Contains(payload, `"last_id":4`) {
				t.Fatal("lost focus or revealed private layer data")
			}
		}
		previous = packet.Ink.ID
		if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
	}
	shared.mu.Lock()
	defer shared.mu.Unlock()
	p := shared.canvas.Committed
	if p == nil || p.objects == nil || p.focusID != 4 || len(p.objects.Objects) != 3 {
		t.Fatal("lost or duplicated edited member")
	}
	items := p.objects.Objects
	if items[2].Cell != "b2" || items[2].Color != "green" || items[2].Symbol != "☂" || items[2].ID != 4 || items[1].ID != 3 {
		t.Fatal(items)
	}
}

func TestIndependentLinesAreEditable(t *testing.T) {
	p := &canvasPlan{Color: "yellow", contours: `{"points":["50,50","120,50","|","250,40","300,100","|","500,10","500,100"]}`}
	c := p.catalog()
	if c == nil || len(c.Objects) != 3 {
		t.Fatal("missing disconnected lines")
	}
	next, raw, ok := c.apply(objectDelta{ID: 2, Color: "green"})
	if !ok || next.Objects[0] != c.Objects[0] || next.Objects[2] != c.Objects[2] {
		t.Fatal("recolored unrelated object")
	}
	pts := projectedObjects(t, nil, raw)
	if len(pts) != 6 || pts[2].Color != "green" || pts[0].Color != "yellow" || pts[4].Color != "yellow" || !pts[2].Move || !pts[4].Move {
		t.Fatal(pts)
	}
	moved, raw, ok := next.apply(objectDelta{ID: 2, ToID: 3, Relation: "below", Gap: 20})
	if !ok || moved.Objects[1].Y != 150 || moved.Objects[1].X != 500 {
		t.Fatal("incorrect edge placement")
	}
	after := projectedObjects(t, nil, raw)
	if !slices.Equal(pts[:2], after[:2]) || !slices.Equal(pts[4:], after[4:]) {
		t.Fatal("unrelated translation")
	}
}

// Vary dimensions, aspect ratio, anchoring, row, direction, and neighbor
// order. The checker projects centers independently on rectangular grids.
func TestObjectTranslationMatrix(t *testing.T) {
	cases := 0
	for cols := 2; cols <= 12; cols++ {
		for rows := 2; rows <= 10; rows++ {
			side := 700 / max(cols, rows)
			x0, y0 := 10+cols*5, 25+rows*3
			x1, y1 := x0+cols*side, y0+rows*side
			base := fmt.Sprintf(`{"strokes":[{"color":"gray","fill":true,"path":"M %d %d L %d %d L %d %d L %d %d Z","tiles":{"rows":%d,"columns":%d,"alternate":"mint"}}]}`, x0, y0, x1, y0, x1, y1, x0, y1, rows, cols)
			grid := gridFromGeometry(base)
			if grid == nil {
				t.Fatal("invalid fixture")
			}
			for _, s := range []struct {
				shift  string
				dx, dy int
			}{{"up", 0, -1}, {"down", 0, 1}, {"left", -1, 0}, {"right", 1, 0}} {
				cases++
				x, y := (rows*5+cols)%cols, (cols*7+rows)%rows
				x = max(0, min(cols-1, x+s.dx)) - s.dx
				y = max(0, min(rows-1, y+s.dy)) - s.dy
				nx, ny := x+s.dx, y+s.dy
				icons := func(i, j int) string {
					return fmt.Sprintf(`{"color":"orange","symbols":"%s◆%s","row":%d}`, strings.Repeat(" ", i), strings.Repeat(" ", cols-i-1), j+1)
				}
				// Both objects have identical appearance. A take-first or
				// take-last strategy cannot satisfy both stacking orders.
				a, b := icons(x, y), icons((x+1)%cols, (y+1)%rows)
				id := 1
				if (cases+rows)%3 == 0 {
					a, b = b, a
					id = 2
				}
				raw := `{"strokes":[` + a + "," + b + "]}"
				c, ok := newObjectCatalog(raw, grid)
				if !ok {
					t.Fatal("invalid object pair")
				}
				before := projectedObjects(t, grid, raw)
				var previous string
				for _, d := range []objectDelta{
					{ID: id, Shift: s.shift, Distance: 1},
					{ID: id, Cell: fmt.Sprintf("%c%d", 'A'+nx, rows-ny)},
					{ID: id, Column: nx + 1, Row: ny + 1},
				} {
					_, result, ok := c.apply(d)
					if !ok || previous != "" && previous != result {
						t.Fatalf("inconsistent translation on %dx%d, %+v", cols, rows, d)
					}
					previous = result
					after := projectedObjects(t, grid, result)
					j, other := (id-1)*2, (2-id)*2
					if len(after) != 4 || !slices.Equal(before[other:other+2], after[other:other+2]) ||
						after[j].X+after[j+1].X != 2*(x0+side*nx)+(side+1)/2*2 ||
						after[j].Y+after[j+1].Y != 2*(y0+side*ny)+(side+1)/2*2 {
						t.Fatalf("misplaced member %d on %dx%d: %+v", id, cols, rows, after)
					}
				}
			}
		}
	}
	t.Logf("%d placements with three equivalent representations each", cases)
}

func TestGridLayoutIsBoundedAndResumable(t *testing.T) {
	const layout = `{"columns":7,"rows":3,"first":"purple","alternate":"gray"}`
	request := func(grid string) string {
		return `{"mode":"ink","drawing":{"edit":"add_separate","grid":` + grid + `}}`
	}
	c, err := decodeContext([]byte(request(layout)))
	if err != nil || c.Layout == nil || c.Color != "multicolor" {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(layout, "purple", "gray", 1),
		strings.Replace(layout, "7", "120", 1),
		strings.Replace(layout, "7", "0", 1),
		strings.Replace(layout, "7", "7,\"columns\":2", 1),
		strings.Replace(layout, "7", "7,\"target\":1", 1),
	} {
		if _, err := decodeContext([]byte(request(bad))); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	r := new(response)
	s := &session{active: r}
	s.prepareCanvas(r, c, "Draw an empty grid")
	next := new(response)
	s.active = next
	resumed := s.prepareCanvas(next, turnContext{Mode: "ink", Edit: "resume"}, "go on")
	if resumed.Layout == nil || *resumed.Layout != *c.Layout {
		t.Fatal("lost typed layout")
	}
	raw := resumed.Layout.geometry()
	grid := gridFromGeometry(raw)
	if grid == nil || grid.rows != 3 || grid.columns != 7 || grid.colors != [2]string{"purple", "gray"} {
		t.Fatal(raw)
	}
	pts := projectedObjects(t, nil, raw)
	if len(pts) != 105 || pts[0].X != 100 || pts[0].Y < 300 || pts[0].Color != "purple" || pts[5].Color != "gray" {
		t.Fatal("incorrect layer projection")
	}
}

func TestMissingPlacementCountRequiresIsolatedDecision(t *testing.T) {
	for _, n := range []int{0, 3} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{{ID: "count", Name: "plan_placement", Arguments: fmt.Sprintf(`{"count":%d}`, n)}}}}}}
		s := &session{provider: &Provider{model: m}}
		r := &response{drawing: &canvasPlan{Request: "Add the items"}, base: &canvasPlan{contours: placementBase, Design: "grid"}, priorInk: "private-layer"}
		got, err := s.populationSize(t.Context(), r)
		if err != nil || got != n {
			t.Fatal(got, err)
		}
		req := m.requests()[0]
		if len(req.Tools) != 1 || req.Tools[0].Name != "plan_placement" || strings.Contains(req.Messages[1].Content, r.priorInk) {
			t.Fatal("leaked dispatch authority")
		}
	}
}

func TestSymbolIdentityDoesNotFollowPaint(t *testing.T) {
	c, ok := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	if !ok {
		t.Fatal("no catalog")
	}
	next, _, ok := c.apply(objectDelta{ID: 1, Color: "green"})
	if !ok || c.Objects[0].Name == "" || next.Objects[0].Name != c.Objects[0].Name {
		t.Fatal("paint altered identity")
	}
	replaced, _, ok := next.apply(objectDelta{ID: 1, Symbol: "☂"})
	if !ok || replaced.Objects[0].Name == next.Objects[0].Name || replaced.Objects[0].Name != c.Objects[3].Name || replaced.Objects[0].Color != "green" {
		t.Fatal("replacement identity was stale")
	}
}
