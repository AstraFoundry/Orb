package cascade

import (
	"encoding/json"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestConfirmedStructuralRevision(t *testing.T) {
	for _, tc := range []struct {
		name              string
		g                 gridLayout
		redesign, planned bool
	}{
		{"lattice", gridLayout{Rows: 19, Columns: 19, Lines: true, First: "brown", Alternate: "black", DotInset: 4}, true, false},
		{"rectangular", gridLayout{Rows: 4, Columns: 7, First: "teal", Alternate: "yellow"}, false, false},
		{"planned", gridLayout{Rows: 9, Columns: 11, First: "mint", Alternate: "purple", Lines: true}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			drawing := map[string]any{"edit": "replace_latest", "brush": "grid", "redesign": tc.redesign, "connected": false, "design": "new layout"}
			if !tc.planned {
				drawing["grid"] = tc.g
			}
			proposal, _ := json.Marshal(map[string]any{"mode": "ink", "drawing": drawing})
			script := [][]llm.Delta{{{Text: string(proposal), Done: true}}}
			if tc.planned {
				layout, _ := json.Marshal(tc.g)
				script = append(script, []llm.Delta{{Text: string(layout), Done: true}})
			}
			s, _ := openFeedbackGrid(t, script...)
			before := s.canvasSnapshot()
			if err := s.SendText("Replace the current layout."); err != nil {
				t.Fatal(err)
			}
			ev := waitEvent(t, s, realtime.ToolCall)
			if ev.PriorInk == "" || ev.PriorInk != before.mark || ev.Tool != realtime.AnnotateScreen {
				t.Fatal("not an in-place replacement")
			}
			mid := s.canvasSnapshot()
			if mid.Committed != before.Committed {
				t.Fatal("unacknowledged revision became current")
			}
			if err := s.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
				t.Fatal(err)
			}
			waitEvent(t, s, realtime.ResponseDone)
			after := s.canvasSnapshot()
			if len(after.Layers) != 1 || after.mark == before.mark || after.Committed.layout == nil || *after.Committed.layout != tc.g || after.Layers[0].Columns != tc.g.Columns || after.Layers[0].Rows != tc.g.Rows || after.Recent[len(after.Recent)-1].Action != "replace" {
				t.Fatalf("wrong committed construction %+v", after.Layers)
			}
		})
	}
}

func TestSubmissionEvidenceIsScopedToCurrentInstruction(t *testing.T) {
	for _, tc := range []struct {
		query, text string
		want        bool
	}{
		{"music", "Change it to music and press Enter", true},
		{"press Enter", "Type press Enter", false},
		{"music", "Change the query to music", false},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"action":"submit_now","evidence":"press Enter"}`}}}}
		s := &session{provider: &Provider{model: m}}
		ok, err := s.submissionRequested(t.Context(), tc.text, tc.query, false)
		if ok != tc.want || tc.want && err != nil {
			t.Fatalf("unexpected decision %v, %v", ok, err)
		}
	}
}
