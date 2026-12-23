package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestFreeReplanKeepsObservedConstraints(t *testing.T) {
	const raw = `{"strokes":[{"color":"teal","path":"M 10 100 L 61 201 L 40 207 Z","fill":true},{"color":"orange","path":"M 450 700 Q 510 710 860 990","fill":false}]}`
	c, ok := newObjectCatalog(raw, nil)
	if !ok {
		t.Fatal("fixture")
	}
	c.Objects[0].ID = 7
	start := slices.Clone(c.Objects)
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Use any one available member. Move it to the left."}}
	for _, input := range []string{`{"id":7,"shift":"left","distance":30}`, `{"ids":[2,7],"shift":"left","distance":30}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Text: input, Done: true}}, {{Text: `{"id":2,"shift":"left","distance":30}`, Done: true}}}, objectVerdicts: []string{`{"authority":"unconditional","decision":"accept"}`}}
		s := session{provider: &Provider{model: m}}
		stream := &inkStream{}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, stream)
		if err != nil || p.next == nil || p.firstIssue != invalidPosition || !stream.repairAttempted || stream.attempted || len(m.requests()) != 2 || !slices.Equal(start, c.Objects) || p.next.Objects[0] != start[0] || p.next.Objects[1].X != start[1].X-30 {
			t.Fatal(err, p.issue, p.firstIssue)
		}
		var feedback struct {
			Source []int `json:"rejected_free_positions"`
			Input  struct {
				Margins []struct{ ID, Left, Right, Up, Down int } `json:"canvas_margins"`
			} `json:"task_input"`
		}
		content := m.requests()[1].Messages[1].Content
		if json.Unmarshal([]byte(content), &feedback) != nil || !slices.Equal(feedback.Source, []int{7}) || len(feedback.Input.Margins) != 2 || strings.Contains(content, "M 10") {
			t.Fatal("free geometry missing, misattributed or leaked", feedback)
		}
		a := feedback.Input.Margins[0]
		if a.ID != 7 || a.Left != 10 || a.Right != 939 || a.Up != 100 || a.Down != 793 {
			t.Fatal(a)
		}
	}
}
