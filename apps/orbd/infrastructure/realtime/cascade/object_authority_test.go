package cascade

import (
	"testing"

	"orb.local/core/llm"
)

// A valid patch and approval of its geometry cannot substitute for the
// reviewer's separate assessment of authority against the original state.
func TestPreflightNeedsAuthorityEvenForValidGeometry(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, ok := newObjectCatalog(iconLayout, g)
	if !ok {
		t.Fatal("fixture")
	}
	for _, tc := range []struct {
		result    string
		permitted bool
	}{
		{`{"decision":"accept"}`, false},
		{`{"decision":"wrong_effect"}`, false},
		{`{"decision":"accept","authority":"unknown"}`, false},
		{`{"decision":"accept","authority":"denied"}`, false},
		{`{"decision":"accept","authority":"invalid"}`, false},
		{`{"decision":"accept","authority":"unconditional","authority":"denied"}`, false},
		{`{"decision":"accept","authority":"conditions_met"}`, true},
		{`{"decision":"accept","authority":"unconditional"}`, true},
		{`{"decision":"wrong_effect","authority":"denied"}`, false},
	} {
		m := &scriptModel{objectVerdicts: []string{tc.result}, script: [][]llm.Delta{{{Done: true, Text: `{"id":3,"cell":"c1"}`}}, {{Done: true, Text: `{"id":4,"cell":"a1"}`}}}}
		s := session{provider: &Provider{model: m}}
		task := objectTask{catalog: c, plan: &canvasPlan{Request: "Move a shape."}}
		sketch := &inkStream{grid: g}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, sketch)
		if err != nil || (p.next != nil) != tc.permitted || sketch.attempted || sketch.repairAttempted || len(m.objectChecks) != 1 || len(m.requests()) != 1 {
			t.Errorf("%s issue=%s permitted=%v calls=%d err=%v", tc.result, p.issue, p.next != nil, len(m.requests()), err)
		}
	}
}
