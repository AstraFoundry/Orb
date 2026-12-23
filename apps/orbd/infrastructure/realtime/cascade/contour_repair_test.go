package cascade

import (
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestEmptyAuthorizedPopulationV2(t *testing.T) {
	const good = `{"strokes":[{"cell":"a1","color":"red","symbol":"★"},{"cell":"b2","color":"green","symbol":"☂"}]}`
	for _, tc := range []struct {
		name, draft string
		queries     int
		ok          bool
	}{
		{"complete", "{}", 1, true}, {"streamed", "{ }", 1, true},
		{"unknown", `{"clear":true}`, 0, false}, {"duplicate", `{"strokes":[],"strokes":[]}`, 0, false},
		{"array", "[]", 0, false}, {"null", "null", 0, false}, {"malformed", "{}}", 0, false},
		{"optional", "{}", 0, false}, {"preview", "{}", 0, false}, {"spent", "{}", 0, false}, {"no count", "{}", 0, false}, {"no grid", "{}", 0, false},
		{"another action", "{}", 0, false}, {"no detail", "{}", 0, false}, {"partial", "{}", 0, false},
		{"bad repair", "{}", 1, false}, {"occupied", "{}", 1, true}, {"extra tool", "{}", 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := gridFromGeometry(placementBase)
			g.symbolCount = 2
			p := &inkStream{grid: g, detail: true, display: turnContext{Color: "multicolor"}.displayStyle()}
			draft := []llm.ToolCall{geometryCall("original", tc.draft)}
			repair := []llm.ToolCall{geometryCall("replacement", good)}
			switch tc.name {
			case "streamed":
				p.appendDrawing(draft[0])
			case "preview":
				p.attempted = true
			case "spent":
				p.repairAttempted = true
			case "no count":
				g.symbolCount = 0
			case "no grid":
				p.grid = nil
			case "another action":
				draft = append(draft, geometryCall("other", good))
			case "no detail":
				p.detail = false
			case "bad repair":
				repair[0].Arguments = "{}"
			case "occupied":
				g.occupied = map[string]gridMember{"1,2": {Symbol: "☀"}}
			case "extra tool":
				repair = append(repair, geometryCall("third", good))
			}
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: repair}}}}
			s := &session{provider: &Provider{model: m}}
			req := llm.Request{Tools: []llm.Tool{{Name: realtime.AnnotateScreen}}, RequireTool: tc.name != "optional", StreamArguments: true}
			calls, err := s.finishDrawing(t.Context(), req, p, draft, tc.name != "partial")
			if (err == nil) != tc.ok || len(m.requests()) != tc.queries {
				t.Fatalf("err %v queries %d", err, len(m.requests()))
			}
			if tc.queries > 0 && (!p.repairAttempted || s.correctContours(t.Context(), req, p, []llm.ToolCall{geometryCall("other", "{}")})) {
				t.Fatal("repair budget")
			}
			if tc.ok {
				c, ok := newObjectCatalog(p.contours, g)
				if len(calls) != 1 || calls[0].ID != "original" || !ok || len(c.Objects) != 2 || c.Objects[0].Cell != "a1" || c.Objects[1].Cell != "b2" {
					t.Fatal("invalid placement")
				}
			}
		})
	}
}
