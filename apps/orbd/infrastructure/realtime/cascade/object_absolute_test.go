package cascade

import (
	"encoding/json"
	"slices"
	"testing"

	"orb.local/core/llm"
)

// A measured address is an additional way to move a retained shape. No
// conversion to local units, loss of subpaths or implied ownership follows.
const shelfGeometry = `{"strokes":[{"color":"white","fill":true,"path":"M 50 200 L 950 200 L 950 800 L 50 800 Z","tiles":{"rows":2,"columns":3,"alternate":"black"}}]}`

func TestAbsoluteMemberTravel(t *testing.T) {
	const raw = `{"strokes":[{"path":"M 98 323 L 149 251 L 257 354 Z M 136 381 L 185 381 L 185 433 L 136 433 Z","fill":true,"color":"purple"},{"path":"M 453 550 Q 481 555 500 661","fill":false,"color":"green"}]}`
	grid := gridFromGeometry(shelfGeometry)
	c, ok := newObjectCatalog(raw, grid)
	if !ok {
		t.Fatal("invalid fixture")
	}
	if c.Objects[0].Cell != "a2" || c.Objects[1].Cell != "b1" {
		t.Fatal("unmeasured addresses", c.Objects)
	}
	task := objectTask{catalog: c, frame: grid, plan: &canvasPlan{delegated: true}}
	if cells := task.vacantCells(); !slices.Equal(cells, []string{"b2", "c2", "a1", "c1"}) {
		t.Fatal("wrong observed vacancies", cells)
	}
	source := projectedObjects(t, grid, raw)
	for _, dst := range []string{"b1", "c1", "a2"} {
		p, issue := task.validatePatch([]byte(`{"id":1,"cell":"`+dst+`"}`), grid)
		if issue != "" || p.next == nil || !p.change.translateInk || p.next.Objects[0].Cell != dst || p.next.Objects[1] != c.Objects[1] {
			t.Fatal("non-atomic translation", dst, issue)
		}
		target := projectedObjects(t, grid, p.args)
		if len(target) != len(source) {
			t.Fatal("shape changed")
		}
		dx, dy := map[string]int{"a2": 0, "b1": 300, "c1": 600}[dst], map[string]int{"a2": 0, "b1": 300, "c1": 300}[dst]
		for i, p := range source {
			if p.X < 350 {
				p.X += dx
				p.Y += dy
			}
			if p != target[i] {
				t.Fatal("projected point changed", dst, i, p, target[i])
			}
		}
		reread, ok := newObjectCatalog(p.args, grid)
		if !ok || !slices.Equal(reread.Objects, p.next.Objects) {
			t.Fatal("lossy serialization")
		}
		if dst == "b1" {
			if _, ok := p.next.byCell(dst); ok {
				t.Fatal("stack became unique")
			}
		}
		task.catalog = p.next
	}
}

func TestAbsoluteMemberScope(t *testing.T) {
	const raw = `{"strokes":[{"color":"red","fill":false,"path":"M 311 337 L 423 344"},{"color":"blue","fill":true,"path":"M 180 330 L 210 350 L 150 350 Z"}]}`
	for _, grid := range []*tileGrid{nil, gridFromGeometry(shelfGeometry)} {
		c, ok := newObjectCatalog(raw, grid)
		if !ok || c.Objects[0].Cell != "" {
			t.Fatal("assigned multi-cell path")
		}
		if _, _, issue := c.applyDelta(objectDelta{ID: 1, Cell: "b1"}); issue != invalidPosition {
			t.Fatal("snapped ambiguous shape")
		}
		if grid == nil {
			if c.Objects[1].Cell != "" {
				t.Fatal("unbound frame granted edit")
			}
			continue
		}
		if c.Objects[1].Cell != "a2" {
			t.Fatal("missing address")
		}
		x, y := 350, 450
		next, _, change, issue := c.correctDelta(objectDelta{ID: 2, X: &x, Y: &y}, nil)
		if issue != "" || !change.translateInk || next.Objects[1].Cell != "" || next.Objects[1].X != x || next.Objects[1].Y != y {
			t.Fatal("did not preserve free placement", issue)
		}
	}
}

func TestDirectGridReviewAndRepairSeeMeasuredTravel(t *testing.T) {
	grid := gridFromGeometry(shelfGeometry)
	c, _ := newObjectCatalog(iconLayout, grid)
	prev, _, _ := c.applyDelta(objectDelta{ID: 4, Cell: "b2"})
	last := drawingEffect{Action: "translate", Layer: 2, Animated: true, Changes: memberChanges(c.Objects, prev.Objects, nil)}
	task := objectTask{catalog: prev, frame: grid, plan: &canvasPlan{layer: 2, Request: "The weather station should end two columns to the east."}, recent: []drawingEffect{last}}
	m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"id":3,"cell":"b1"}`}}, {{Done: true, Text: `{"id":3,"cell":"c1"}`}}}, objectVerdicts: []string{`{"authority":"unconditional","decision":"wrong_effect","reference":"independent"}`, `{"authority":"unconditional","decision":"accept","reference":"independent"}`}}
	s := session{provider: &Provider{model: m}}
	p, err := s.planObject(t.Context(), task.editRequest(4, nil), task, &inkStream{grid: grid})
	if err != nil || p.next == nil || len(m.objectChecks) != 2 || len(m.requests()) != 2 {
		t.Fatal("no correction", p.issue, err)
	}
	for i, req := range []llm.Request{m.objectChecks[0], m.requests()[1], m.objectChecks[1]} {
		var obs struct {
			Travel *stepCandidate `json:"measured_travel"`
		}
		if json.Unmarshal([]byte(req.Messages[1].Content), &obs) != nil || obs.Travel == nil || obs.Travel.From != "a1" || obs.Travel.Right != 1+i/2 || obs.Travel.Up != 0 || len(obs.Travel.Between) != i/2 {
			t.Fatal("missing measured travel", i, obs.Travel)
		}
	}
}

func TestConditionalPlacementAcrossRetainedStacks(t *testing.T) {
	g := gridFromGeometry(shelfGeometry)
	c, _ := newObjectCatalog(`{"strokes":[{"row":1,"color":"purple","symbols":"◆  "},{"row":1,"color":"green","symbols":"◆  "},{"row":2,"color":"red","symbols":" ♥ "}]}`, g)
	g.occupied = map[string]gridMember{"3,2": {Layer: 2, ID: 1, Color: "blue", Symbol: "●"}}
	task := objectTask{frame: g, catalog: c, plan: &canvasPlan{layer: 3}}
	props := task.editRequest(0, nil).Tools[0].Parameters["properties"].(map[string]any)
	blocked, ok := props["blocked_cell"].(map[string]any)
	if !ok || !slices.Equal(blocked["enum"].([]string), []string{"a2", "b1", "c1"}) {
		t.Fatal("hidden or cross-layer destination missing", blocked)
	}
	for _, tc := range []struct {
		raw   string
		issue string
	}{
		{`{"source_cell":"B1","blocked_cell":"a2"}`, targetOccupied},
		{`{"id":2,"blocked_cell":"C1"}`, targetOccupied},
		{`{"id":2,"blocked_cell":"a2"}`, invalidReference},
		{`{"id":2,"blocked_cell":"a1"}`, invalidReference},
		{`{"source_cell":"a2","blocked_cell":"c1"}`, invalidReference},
		{`{"id":1,"blocked_cell":"c1","cell":"b1"}`, invalidReference},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: tc.raw}}, {{Done: true, Text: `{"id":1,"cell":"b2"}`}}}}
		s := session{provider: &Provider{model: m}}
		sketch := &inkStream{grid: g}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, sketch)
		if err != nil || p.next != nil || p.args != "" || p.issue != tc.issue || len(m.requests()) != 1 || sketch.repairAttempted || sketch.attempted || (p.rejectedStep != nil) != (tc.issue == targetOccupied) {
			t.Fatal("refusal became authority", tc, p, err)
		}
	}
}

func TestReviewDistinguishesFinalVetoFromRevisableObstacle(t *testing.T) {
	g := gridFromGeometry(shelfGeometry)
	c, _ := newObjectCatalog(iconLayout, g)
	for _, tc := range []struct {
		instruction, verdict, issue string
		attempts                    int
	}{
		{"Use this exact destination only if reachable.", `{"authority":"unconditional","decision":"blocked_path","final_veto":true}`, blockedPath, 1},
		{"Pick another reachable address when obstructed.", `{"authority":"unconditional","decision":"blocked_path"}`, "", 2},
		{"Continue.", `{"authority":"unconditional","decision":"accept","final_veto":true}`, unverifiedChange, 1},
	} {
		task := objectTask{catalog: c, frame: g, plan: &canvasPlan{layer: 2, Request: tc.instruction}}
		m := &scriptModel{objectVerdicts: []string{tc.verdict, `{"authority":"unconditional","decision":"accept"}`}, script: [][]llm.Delta{{{Done: true, Text: `{"id":4,"cell":"a1"}`}}, {{Done: true, Text: `{"id":4,"cell":"c1"}`}}}}
		s := session{provider: &Provider{model: m}}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: g})
		if err != nil || len(m.requests()) != tc.attempts || len(m.objectChecks) != tc.attempts || p.issue != tc.issue || (p.next != nil) != (tc.issue == "") {
			t.Fatal("unexpected revision", tc, p, err)
		}
		if tc.attempts == 2 {
			var obs struct {
				Travel *stepCandidate `json:"measured_travel"`
			}
			if json.Unmarshal([]byte(m.requests()[1].Messages[1].Content), &obs) != nil || obs.Travel == nil || len(obs.Travel.Occupants) != 1 || obs.Travel.Occupants[0].ID != 3 || obs.Travel.Origin.Cell != "b1" || obs.Travel.To != "a1" || p.next.Objects[3].Cell != "c1" {
				t.Fatal("missing observation or revision", obs.Travel)
			}
		}
	}
}

// Quantization control. A nonintegral pitch can change the rounded span
// even when the local path and unrounded bounds remain fixed. Verify each
// sample independently. Keep the installed exact-size check separate.
func TestMemberTranslationFractionalPitch(t *testing.T) {
	const layout = `{"strokes":[{"kind":"rect","points":[100,100,900,900],"color":"white","fill":true,"tiles":{"rows":3,"columns":3,"alternate":"gray"}}]}`
	const item = `{"strokes":[{"kind":"square","span_percent":88,"cells":["a2"],"fill":true,"color":"green"}]}`
	grid := gridFromGeometry(layout)
	c, ok := newObjectCatalog(item, grid)
	if !ok {
		t.Fatal("missing shape")
	}
	next, moved, change, issue := c.correctDelta(objectDelta{ID: 1, Cell: "b2"}, nil)
	if issue != "" || !change.translateInk || next.Objects[0].Width != 880 || next.Objects[0].Width != c.Objects[0].Width {
		t.Fatal("local design changed")
	}
	for i, raw := range []string{item, moved} {
		pts := projectedObjects(t, grid, raw)
		// The horizontal extremes are 116 and 350 2/3 at the first
		// placement and 382 2/3 and 617 1/3 at the second.
		if len(pts) != 5 || pts[0].X != []int{116, 383}[i] || pts[1].X != []int{351, 617}[i] || pts[0].Y != 383 || pts[2].Y != 617 {
			t.Fatal("projection changed", pts)
		}
		t.Logf("local width %d, projected width %d", c.Objects[0].Width, pts[1].X-pts[0].X)
	}
}

func TestCrossCellReviewKeepsExactOffset(t *testing.T) {
	grid := gridFromGeometry(shelfGeometry)
	const raw = `{"strokes":[{"color":"blue","fill":true,"path":"M 180 330 L 210 350 L 150 350 Z"},{"color":"orange","fill":true,"path":"M 710 600 L 780 600 L 740 680 Z"}]}`
	c, ok := newObjectCatalog(raw, grid)
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{catalog: c, frame: grid, plan: &canvasPlan{layer: 2}}
	for _, dx := range []int{290, 310} {
		next, _, issue := c.applyDelta(objectDelta{ID: 1, Shift: "right", Distance: dx})
		if issue != "" {
			t.Fatal(issue)
		}
		preview := task.preview(objectPatch{next: next})
		dest := task.destination(preview)
		if dest == nil || dest.Cell != "b2" {
			t.Fatal(dest)
		}
		wire, err := task.placementReview(preview, dest, c.memberFrame(2))
		var v struct {
			Travel struct {
				Right int        `json:"columns_right_signed"`
				From  freeBounds `json:"design_bounds_before"`
				To    freeBounds `json:"design_bounds_after"`
			} `json:"measured_travel"`
		}
		if err != nil || json.Unmarshal(wire, &v) != nil || v.Travel.Right != 1 || v.Travel.From.Left != 150 || v.Travel.To.Left != 150+dx || v.Travel.To.Right != 210+dx {
			t.Errorf("dx=%d got %+v", dx, v)
		}
	}
}
