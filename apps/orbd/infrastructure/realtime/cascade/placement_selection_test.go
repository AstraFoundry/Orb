package cascade

import (
	"encoding/json"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Scripted decisions exercise the handoff from selection to the renderer.
// They do not measure whether a model can infer the requested design.
func TestResolvedPlacementKeepsRepresentation(t *testing.T) {
	for _, tc := range []struct {
		name, request, design, extra, record string
		want                                 inkObject
	}{
		{"filled", "Same scale, at D2.", "Filled red circle with diameter 30% at D2", "",
			`{"kind":"circle","span_percent":30,"cells":["4,2"],"fill":true,"color":"red"}`,
			inkObject{Kind: "circle", Cell: "d2", Width: 300, Fill: true}},
		{"outline", "上面的那一格也照刚才的画法。", "Red outlined square, side 55% at B3", "",
			`{"kind":"square","span_percent":55,"cells":["2,1"],"fill":false,"color":"red"}`,
			inkObject{Kind: "square", Cell: "b3", Width: 550}},
		{"literal", "Use the square character instead.", "Red glyph □ at B3", `,"symbol_count":1`,
			`{"symbol":"□","column":2,"row_from_bottom":3,"color":"red"}`,
			inkObject{Symbol: "□", Cell: "b3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := openFeedbackGrid(t,
				[]llm.Delta{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_detail","brush":"shape","layer":1,"color":"red","design":"` + tc.design + `"` + tc.extra + `}}`}},
				[]llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{geometryCall("ink", `{"strokes":[`+tc.record+`]}`)}}},
			)
			if err := s.SendText(tc.request); err != nil {
				t.Fatal(err)
			}
			ev := waitEvent(t, s, realtime.ToolCall)
			if err := s.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, s, realtime.ResponseDone)
			reqs := m.requests()
			if len(reqs) < 3 || len(reqs[2].Tools) != 1 || reqs[2].Tools[0].Name != realtime.AnnotateScreen {
				t.Fatal("reopened resolved placement")
			}
			var data struct{ Desired canvasPlan }
			if json.Unmarshal([]byte(reqs[2].Messages[1].Content), &data) != nil || data.Desired.Design != tc.design || data.Desired.Request != tc.request || data.Desired.Color != "red" {
				t.Fatalf("lost placement evidence: %+v", data.Desired)
			}
			state, _ := s.canvasFacts()
			if state == nil || len(state.Layers) != 2 || state.Committed.objects == nil || len(state.Committed.objects.Objects) != 1 {
				t.Fatal("missing addition")
			}
			o := state.Committed.objects.Objects[0]
			if o.Symbol != tc.want.Symbol || o.Kind != tc.want.Kind || o.Fill != tc.want.Fill || o.Width != tc.want.Width || o.Cell != tc.want.Cell || o.Color != "red" {
				t.Fatalf("wrong retained geometry: %+v", o)
			}
		})
	}
}

func TestResolvedShapeRejectsSubstitutes(t *testing.T) {
	for _, record := range []string{
		`{"row":2,"symbols":" ● ","color":"red"}`,
		`{"kind":"circle","span_percent":30,"cells":["2,2"],"fill":true,"color":"green"}`,
		`{"kind":"circle","span_percent":30,"points":[500,500,200],"cells":["2,2"],"fill":true,"color":"red"}`,
	} {
		c := turnContext{Mode: "ink", Edit: "add_detail", Brush: "shape", Design: "red disk", Color: "red", detail: true, grid: gridFromGeometry(placementBase)}
		p := (&session{}).drawingStream(t.Context(), &response{}, c)
		p.send = func(string) string { t.Fatal("previewed rejected geometry"); return "" }
		p.previewDisplay(`{"strokes":[` + record + ",")
		if p.finishDisplay([]llm.ToolCall{geometryCall("ink", `{"strokes":[`+record+`]}`)}) {
			t.Fatalf("accepted substitute: %s", record)
		}
	}
}
