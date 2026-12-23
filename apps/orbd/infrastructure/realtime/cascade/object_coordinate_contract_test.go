package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestEditGridOffersOneFrameAndDecodesLegacyRows(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	tool, err := json.Marshal(task.editRequest(0, nil).Tools[0].Parameters)
	if err != nil || !strings.Contains(string(tool), `"cell":`) {
		t.Fatal("missing named destination", err)
	}
	if strings.Contains(string(tool), `"row":`) || strings.Contains(string(tool), `"column":`) {
		t.Error("editor advertised conflicting renderer coordinates")
	}
	for _, raw := range []string{`{"id":4,"cell":"B2"}`, `{"id":4,"column":2,"row":1}`, `{"edits":[{"id":4,"column":2,"row":1}]}`} {
		p, issue := task.validatePatch([]byte(raw), c.grid)
		if issue != "" || p.next.Objects[3].Cell != "b2" || p.next.Objects[3].Row != 1 {
			t.Fatal("lost rendered position", issue)
		}
	}
}

func TestInvalidGridRepairObservesSourceWithoutEchoingProposal(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	for _, raw := range []string{`{"id":4,"cell":"private-proposal"}`, `{"source_cell":"B1","shift":"down","distance":1}`, `{"id":4,"cell":"b2","column":2,"row":2}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: raw}}, {{Done: true, Text: `{}`}}}}
		s := session{provider: &Provider{model: m}}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: c.grid})
		if err != nil || p.firstIssue != invalidPosition || p.issue != noTarget || p.next != nil || p.rejectedStep != nil || len(m.requests()) != 2 || len(m.objectChecks) != 0 {
			t.Fatalf("unsafe repair %+v %v", p, err)
		}
		var data struct {
			Source *movementFrame `json:"rejected_position_source"`
		}
		body := m.requests()[1].Messages[1].Content
		if json.Unmarshal([]byte(body), &data) != nil || data.Source == nil || data.Source.Cell != "b1" || data.Source.Neighbors["above"] != "b2" || data.Source.Neighbors["below"] != "" || strings.Contains(body, "private-proposal") {
			t.Error("missing or unsafe position evidence")
		}
	}
}

func TestRejectedGridTravelRequiresOneMeasurablePosition(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	for _, raw := range []string{`{"id":4,"cell":"B2","color":"private-proposal"}`, `{"id":4,"shift":"up","distance":1,"color":"private-proposal"}`, `{"id":4,"to_id":1,"relation":"right","color":"private-proposal"}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: raw}}, {{Done: true, Text: `{}`}}}}
		s := session{provider: &Provider{model: m}}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: c.grid})
		if len(m.requests()) != 2 || !strings.Contains(m.requests()[1].Messages[1].Content, `"proposed_to":"b2"`) || strings.Contains(m.requests()[1].Messages[1].Content, "private-proposal") {
			t.Error("lost measured destination or disclosed rejected style")
		}
		if err != nil || p.firstIssue != invalidStyle || p.issue != noTarget || p.next != nil || p.args != "" || p.rejectedStep == nil || *p.rejectedStep != (rejectedTravel{"b1", "b2", invalidStyle}) || c.Objects[3].Cell != "b1" {
			t.Errorf("missing measured proposal %+v %v", p, err)
		}
	}
}

func TestRejectedGeometryCannotInventTravel(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	for _, tc := range []struct {
		raw      string
		measured bool
	}{
		{`{"id":2,"cell":"a2","path":"private"}`, true},
		{`{"id":2,"cell":"a2","row":1,"path":"private"}`, false},
		{`{"id":2,"cell":"z9","path":"private"}`, false},
		{`{"id":2,"cell":"c2","path":"private"}`, false},
	} {
		p, issue := task.validatePatch([]byte(tc.raw), c.grid)
		if issue != invalidGeometry || p.next != nil || p.args != "" || (p.rejectedStep != nil) != tc.measured {
			t.Fatal("incorrect structural observation", p, issue)
		}
		if tc.measured && *p.rejectedStep != (rejectedTravel{"c2", "a2", invalidGeometry}) {
			t.Fatal("mistook overlap for an occupancy veto", p.rejectedStep)
		}
	}
}

func TestPositionRepairStillRequiresIndependentReview(t *testing.T) {
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":4,"columns":3`, 1))
	c, ok := newObjectCatalog(`{"strokes":[{"row":1,"symbols":"  ✈","color":"green"}]}`, g)
	if !ok {
		t.Fatal("invalid fixture")
	}
	for _, tc := range []struct{ request, decision, issue string }{
		{"Descend one cell.", `{"authority":"unconditional","decision":"accept"}`, ""},
		{"Stay at this altitude.", `{"authority":"unconditional","decision":"wrong_effect"}`, wrongEffect},
	} {
		task := objectTask{catalog: c, plan: &canvasPlan{Request: tc.request}}
		m := &scriptModel{objectVerdicts: []string{tc.decision}, script: [][]llm.Delta{
			{{Done: true, Text: `{"id":1,"cell":"c5"}`}},
			{{Done: true, Text: `{"id":1,"cell":"c3"}`}},
		}}
		s := session{provider: &Provider{model: m}}
		sketch := &inkStream{grid: g}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, sketch)
		if err != nil || len(m.requests()) != 2 || len(m.objectChecks) != 1 || sketch.attempted || p.firstIssue != invalidPosition || p.issue != tc.issue || c.Objects[0].Cell != "c4" {
			t.Fatal("repair altered review or source", p, err)
		}
		if tc.issue == "" {
			if p.next == nil || p.next.Objects[0].Cell != "c3" || p.next.Objects[0].Row != 2 || p.rejectedStep != nil {
				t.Fatal("wrong terminal proposal", p)
			}
		} else if p.next != nil || p.args != "" || p.rejectedStep == nil || *p.rejectedStep != (rejectedTravel{"c4", "c3", wrongEffect}) {
			t.Fatal("failed to preserve the actual veto", p)
		}
	}
}
