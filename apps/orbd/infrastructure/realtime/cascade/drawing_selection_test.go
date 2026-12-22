package cascade

import (
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestDrawingSelectionRepair(t *testing.T) {
	const drawing = `{"edit":"add_detail","layer":1,"connected":false,"brush":"text","color":"red","width":8,"design":"private proposal","caption":"Done."}`
	const mixed = `{"mode":"ink","brush":"text","color":"red","drawing":` + drawing + `}`
	const valid = `{"mode":"ink","drawing":` + drawing + `}`
	for _, tc := range []struct {
		name, draft, fresh  string
		uncertain, repaired bool
		calls               int
	}{
		{"duplicate style", mixed, valid, false, true, 2},
		{"missing mode", `{"drawing":` + drawing + `}`, valid, false, true, 2},
		{"missing mode cannot switch tool", `{"drawing":` + drawing + `}`, `{"mode":"clear"}`, false, false, 2},
		{"wrong mode", `{"mode":"work","drawing":` + drawing + `}`, valid, false, false, 1},
		{"unrelated", mixed, `{"mode":"control"}`, false, false, 2},
		{"clear", mixed, `{"mode":"clear"}`, false, false, 2},
		{"new target", mixed, strings.Replace(valid, `"layer":1`, `"layer":2`, 1), false, false, 2},
		{"new action", mixed, strings.Replace(valid, "add_detail", "replace_layer", 1), false, false, 2},
		{"new color", mixed, strings.Replace(valid, "red", "blue", 1), false, false, 2},
		{"bounded", mixed, mixed, false, false, 2},
		{"private action", strings.Replace(mixed, `"mode"`, `"activate_app":"Finder","mode"`, 1), valid, false, false, 1},
		{"duplicate key", strings.Replace(mixed, `"layer":1`, `"layer":2,"layer":1`, 1), valid, false, false, 1},
		{"conflicting style", strings.Replace(mixed, "red", "blue", 1), valid, false, false, 1},
		{"explicit zero", strings.Replace(mixed, `"mode"`, `"width":0,"mode"`, 1), valid, false, false, 1},
		{"uncertain", mixed, valid, true, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{{{Text: tc.draft, Done: true}}, {{Text: tc.fresh, Done: true}}}}
			s := &session{provider: &Provider{model: model}}
			for _, name := range []string{"left", "right"} {
				s.recordCanvas(&response{nextInk: name, drawing: &canvasPlan{Design: name}, contours: `{"points":["100,100","200,200"]}`}, `{"status":"ink_ready","finish":true}`)
			}
			s.canvas.Uncertain = tc.uncertain
			got, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "Add a red label inside the first layer."}})
			requests := model.requests()
			if len(requests) != tc.calls || (err == nil) != tc.repaired || tc.repaired && (got.Edit != "add_detail" || got.Layer != 1 || got.Brush != "text" || got.Color != "red") {
				t.Fatalf("calls=%d choice=%+v err=%v", len(requests), got, err)
			}
			for _, req := range requests {
				if len(req.Tools) != 1 || req.Tools[0].Name != "select_context" || strings.Contains(req.Messages[0].Content, "private proposal") {
					t.Fatal("unexpected action or untrusted draft in instruction")
				}
			}
		})
	}
}
