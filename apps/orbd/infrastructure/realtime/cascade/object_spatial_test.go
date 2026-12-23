package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestStepGeometryExposesVacanciesWithoutSuggestingPeers(t *testing.T) {
	g := gridFromGeometry(placementBase)
	start, ok := newObjectCatalog(`{"strokes":[{"row":2,"color":"orange","symbols":"☂☂☀"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 1, Cell: "a2"})
	if !ok {
		t.Fatal("move")
	}
	e := drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	task := objectTask{frame: g, plan: &canvasPlan{layer: 2, delegated: true}, recent: []drawingEffect{e}, catalog: current}
	data := task.stepRequest().Messages[1].Content
	if strings.Contains(data, `"parallel_moves"`) || !strings.Contains(data, `"cell":"a2"`) || strings.Contains(data, `"row"`) || strings.Contains(data, "row_from_bottom") || current.Objects[0].Row != 1 {
		t.Fatal("ambiguous projection or modified host geometry")
	}
	if !slices.Contains(task.stepState().Vacancies, "b2") {
		t.Fatal("valid destination missing")
	}
	g.occupied = map[string]gridMember{"2,1": {Symbol: "☎"}}
	if slices.Contains(task.stepState().Vacancies, "b2") {
		t.Fatal("offered occupied destination")
	}
	g.occupied = nil
	task.plan.layer = 3
	if len(task.stepState().Recent) != 0 {
		t.Fatal("cross-layer history")
	}
	task.plan.layer = 2
	task.catalog = start
	if !slices.Contains(task.stepState().Vacancies, "a2") || slices.Contains(task.stepState().Vacancies, "a1") {
		t.Fatal("history overrode the current catalog")
	}
}

func TestOccupiedDestinationEvidence(t *testing.T) {
	c, ok := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Use the other marker's position only if vacant."}}
	for _, raw := range []string{`{"id":4,"cell":"a1"}`, `{"id":4,"relation":"center","to_id":3}`, `{"id":4,"shift":"left","distance":1}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: raw}}}, objectVerdicts: []string{`{"authority":"unconditional","decision":"target_occupied"}`}}
		s := &session{provider: &Provider{model: m}}
		p, err := s.planObject(t.Context(), task.editRequest(4, nil), task, &inkStream{grid: c.grid})
		if err != nil || p.rejectedStep == nil || *p.rejectedStep != (rejectedTravel{From: "b1", To: "a1", Issue: targetOccupied}) || p.issue != targetOccupied || p.next != nil || c.Objects[3].Cell != "b1" || len(m.requests()) != 1 {
			t.Fatalf("lost blocked step or performed mutation %+v", p)
		}
	}
}

func TestMeasuredRelationUsesStationaryMember(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, ok := newObjectCatalog(`{"strokes":[{"row":1,"symbols":"  ☁","color":"blue"},{"row":2,"symbols":"  ☀","color":"orange"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Place the sun next to the cloud, on its left."}}
	for _, tc := range []struct {
		raw      string
		relation string
	}{{`{"id":2,"shift":"left","distance":1}`, "different row and column"}, {`{"id":2,"relation":"left","to_id":1}`, "left"}} {
		p, issue := task.validatePatch([]byte(tc.raw), g)
		if issue != "" {
			t.Fatal(issue)
		}
		m := &scriptModel{}
		s := &session{provider: &Provider{model: m}}
		if issue := s.verifyObject(t.Context(), task, task.preview(p)); issue != "" {
			t.Fatal(issue)
		}
		var decoded struct {
			Destination measuredDestination `json:"destination"`
		}
		if err := json.Unmarshal([]byte(m.objectChecks[0].Messages[1].Content), &decoded); err != nil || len(decoded.Destination.Relations) != 1 || decoded.Destination.Relations[0].Reference != 1 || decoded.Destination.Relations[0].Relation != tc.relation {
			t.Fatalf("relative displacement from the wrong origin %+v %v", decoded, err)
		}
	}
}

func TestPreviousMoverFrameIsSharedButNeverSelectsAnActor(t *testing.T) {
	g := gridFromGeometry(placementBase)
	start, ok := newObjectCatalog(`{"strokes":[{"row":2,"color":"orange","symbols":"☂☂ "}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 2, Cell: "b2"})
	if !ok {
		t.Fatal("move")
	}
	e := drawingEffect{Layer: 3, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, plan: &canvasPlan{layer: 3, Request: "Put the other one to its right on the same row."}, recent: []drawingEffect{e}}
	f := task.recentFrame()
	if f == nil || f.Cell != "b2" || f.ID != 2 || f.Color != "orange" || len(f.Neighbors) != 3 || f.Neighbors["right"] != "c2" || f.Neighbors["left"] != "a2" || f.Neighbors["below"] != "b1" {
		t.Fatalf("wrong orientation %+v", f)
	}
	plan := task.editRequest(2, nil)
	check := func(req llm.Request) {
		t.Helper()
		var seen struct {
			Frame *movementFrame `json:"last_mover"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &seen); err != nil || seen.Frame == nil || seen.Frame.ID != f.ID || seen.Frame.Neighbors["right"] != "c2" {
			t.Fatalf("inconsistent frame: %v %+v", err, seen)
		}
	}
	check(plan)
	m := &scriptModel{}
	s := &session{provider: &Provider{model: m}}
	for _, tc := range []struct{ raw, cell string }{
		{`{"id":1,"shift":"right","distance":1}`, "b1"},
		{`{"id":1,"to_id":2,"relation":"right"}`, "c2"},
	} {
		p, issue := task.validatePatch([]byte(tc.raw), g)
		if issue != "" || p.next.Objects[0].Cell != tc.cell {
			t.Fatalf("silently rewrote proposal: %v %s", p, issue)
		}
		if issue := s.verifyObject(t.Context(), task, task.preview(p)); issue != "" {
			t.Fatal(issue)
		}
		check(m.objectChecks[len(m.objectChecks)-1])
	}
	task.plan.layer++
	if task.recentFrame() != nil {
		t.Fatal("cross-layer anchor")
	}
	task.plan.layer--
	task.catalog = start
	if task.recentFrame() != nil {
		t.Fatal("stale anchor")
	}
	task.catalog = current
	task.recent = append(task.recent, drawingEffect{Layer: 3, Action: "replace"})
	if task.recentFrame() != nil {
		t.Fatal("superseded anchor")
	}
}

func TestVetoBindsDeclaredRelationEvenOnAccept(t *testing.T) {
	g := gridFromGeometry(placementBase)
	old, ok := newObjectCatalog(`{"strokes":[{"row":2,"color":"orange","symbols":"☂☂ "}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := old.apply(objectDelta{ID: 2, Cell: "b2"})
	if !ok {
		t.Fatal("move")
	}
	e := drawingEffect{Layer: 2, Animated: true, Action: "translate", Changes: memberChanges(old.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, plan: &canvasPlan{layer: 2, Request: "Place it relative to that one."}, recent: []drawingEffect{e}}
	t.Run("fresh revision sees measured reference", func(t *testing.T) {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"id":1,"cell":"b1"}`}}, {{Done: true, Text: `{"id":1,"cell":"a2"}`}}}, objectVerdicts: []string{`{"authority":"unconditional","reference":"left_of_last_mover","decision":"wrong_effect"}`, `{"reference":"left_of_last_mover","authority":"unconditional","decision":"accept"}`}}
		s := session{provider: &Provider{model: m}}
		sketch := &inkStream{grid: g}
		p, err := s.planObject(t.Context(), task.editRequest(2, nil), task, sketch)
		reqs := m.requests()
		if err != nil || p.issue != "" || p.next == nil || p.next.Objects[0].Cell != "a2" || len(reqs) != 2 || len(m.objectChecks) != 2 || sketch.attempted || !strings.Contains(reqs[1].Messages[1].Content, `"relation_mismatch":{"reference_cell":"b2","reviewed_relation":"left","adjacent_cell":"a2"}`) {
			t.Fatal(p.issue, err, len(reqs))
		}
	})
	for _, tc := range []struct{ verdict, issue string }{
		{`{"reference":"left_of_last_mover","authority":"unconditional","decision":"accept"}`, wrongEffect},
		{`{"reference":"below_last_mover","authority":"unconditional","decision":"accept"}`, ""},
		{`{"authority":"unconditional","reference":"below_last_mover","decision":"wrong_member"}`, wrongMember},
		{`{"reference":"same_cell","authority":"unconditional","decision":"accept"}`, wrongEffect},
		{`{"authority":"unconditional","decision":"accept"}`, unverifiedChange},
		{`{"reference":"unknown","authority":"unconditional","decision":"accept"}`, unverifiedChange},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"id":1,"cell":"b1"}`}}}, objectVerdicts: []string{tc.verdict}}
		s := session{provider: &Provider{model: m}}
		sketch := &inkStream{grid: g, repairAttempted: true}
		p, err := s.planObject(t.Context(), task.editRequest(2, nil), task, sketch)
		if err != nil || p.issue != tc.issue || (p.next != nil) != (tc.issue == "") || len(m.requests()) != 1 {
			t.Fatalf("%s: %+v %v", tc.verdict, p, err)
		}

	}
}

// A warehouse uses three identical markers distinguished by paint. The
// proposed cart travels northeast to finish WEST of the last mover.
func TestCartPlacementAfterDetour(t *testing.T) {
	grid := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":5,"columns":6`, 1))
	old, ok := newObjectCatalog(`{"strokes":[{"row":5,"symbols":"●     ","color":"orange"},{"row":1,"symbols":"    ● ","color":"green"},{"row":2,"symbols":"●     ","color":"blue"}]}`, grid)
	if !ok {
		t.Fatal("warehouse")
	}
	current, _, ok := old.apply(objectDelta{ID: 2, Cell: "e3"})
	if !ok {
		t.Fatal("move")
	}
	previous := drawingEffect{Layer: 4, Action: "translate", Animated: true, Changes: memberChanges(old.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, plan: &canvasPlan{layer: 4, Request: "Park the orange cart immediately west of the one we just moved."}, prior: []exchange{{"user", "How many hours in a week?"}, {"assistant", "168."}}, recent: []drawingEffect{previous}}
	const correct = `{"id":1,"to_id":2,"relation":"left"}`
	const accept = `{"authority":"unconditional","decision":"accept","reference":"left_of_last_mover"}`
	const veto = `{"authority":"unconditional","decision":"wrong_effect","reference":"left_of_last_mover"}`
	for _, tc := range []struct {
		name          string
		plans, checks []string
		issue         string
	}{
		{"relative", []string{correct}, []string{accept}, ""},
		{"absolute", []string{`{"id":1,"cell":"d3"}`}, []string{accept}, ""},
		{"unrequested travel veto remains binding", []string{correct, correct}, []string{`{"authority":"unconditional","decision":"wrong_distance","reference":"left_of_last_mover"}`}, wrongDistance},
		{"same position after veto", []string{correct, `{"id":1,"cell":"d3"}`}, []string{veto}, wrongEffect},
		{"repair must keep landmark", []string{`{"id":1,"cell":"d2"}`, `{"id":1,"cell":"e4"}`}, []string{accept, `{"authority":"unconditional","decision":"accept","reference":"independent"}`}, wrongEffect},
		{"repair matches landmark", []string{`{"id":1,"cell":"d2"}`, correct}, []string{accept, accept}, ""},
		{"unrelated member veto", []string{`{"id":3,"cell":"d3"}`, correct}, []string{`{"authority":"unconditional","decision":"wrong_member","reference":"left_of_last_mover"}`, accept}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{objectVerdicts: tc.checks}
			for _, p := range tc.plans {
				m.script = append(m.script, []llm.Delta{{Done: true, Text: p}})
			}
			s := session{provider: &Provider{model: m}}
			patch, err := s.planObject(t.Context(), task.editRequest(2, nil), task, &inkStream{grid: grid})
			if err != nil || patch.issue != tc.issue || (patch.next == nil) != (tc.issue != "") || len(m.objectChecks) != len(tc.checks) || len(m.requests()) != len(tc.plans) {
				t.Fatalf("patch %+v err %v reviews %d", patch, err, len(m.objectChecks))
			}
			if tc.issue != "" {
				return
			}
			if !patch.change.translateInk || patch.next.Objects[0].Cell != "d3" || !slices.Equal(patch.next.Objects[1:], current.Objects[1:]) {
				t.Fatal("actor or landmark changed")
			}
			var data struct {
				Candidate struct {
					Last   *relativePosition   `json:"endpoint_from_last_mover"`
					Target measuredDestination `json:"destination"`
				} `json:"proposed_translation"`
			}
			req := m.objectChecks[len(m.objectChecks)-1]
			if err := json.Unmarshal([]byte(req.Messages[1].Content), &data); err != nil {
				t.Fatal(err)
			}
			move := data.Candidate
			choices := req.Tools[0].Parameters["properties"].(map[string]any)["decision"].(map[string]any)["enum"].([]string)
			if slices.Contains(choices, wrongDistance) || slices.Contains(choices, wrongDirection) {
				t.Fatal("competing travel and placement decisions")
			}
			if move.Last == nil || move.Last.Distance != 1 || move.Last.ReferenceCell != "e3" || len(move.Target.Relations) != 2 {
				t.Fatalf("missing projection %+v", move)
			}
			ref := move.Target.Relations[0]
			if ref.Reference != 2 || ref.ReferenceColor != "green" || ref.ReferenceCell != "e3" || ref.Relation != "left" || !ref.SameRow || ref.SameColumn || !ref.Adjacent {
				t.Fatal("incorrect relative placement", ref)
			}
		})
	}
}

func TestMovingMemberCannotBeItsOwnStationaryReference(t *testing.T) {
	grid := gridFromGeometry(placementBase)
	old, ok := newObjectCatalog(`{"strokes":[{"row":2,"color":"orange","symbols":"☂☀ "}]}`, grid)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := old.apply(objectDelta{ID: 2, Cell: "b2"})
	if !ok {
		t.Fatal("first translation")
	}
	task := objectTask{catalog: current, plan: &canvasPlan{layer: 2, Request: "Slide the same one toward the right edge."}, recent: []drawingEffect{{Layer: 2, Animated: true, Action: "translate", Changes: memberChanges(old.Objects, current.Objects, nil)}}}
	p, issue := task.validatePatch([]byte(`{"id":2,"cell":"c2"}`), grid)
	if issue != "" {
		t.Fatal(issue)
	}
	m := &scriptModel{}
	s := session{provider: &Provider{model: m}}
	if issue = s.verifyObject(t.Context(), task, task.preview(p)); issue != "" || len(m.objectChecks) != 1 {
		t.Fatal(issue)
	}
	review := m.objectChecks[0]
	if review.Tools[0].Parameters["properties"].(map[string]any)["reference"] != nil || strings.Contains(review.Messages[1].Content, `"last_mover"`) {
		t.Fatal("moving actor presented as a stationary reference")
	}
	bound := relationMismatch{Reference: "b2", Relation: "right", Adjacent: "c2"}
	if got := s.checkObject(t.Context(), task, task.preview(p), &inkStream{}, &bound); got != wrongEffect || len(m.objectChecks) != 1 {
		t.Fatal("a revision moved the bound landmark", got)
	}
	m.objectVerdicts = []string{`{"authority":"unconditional","decision":"wrong_member"}`}
	if got := s.verifyObject(t.Context(), task, task.preview(p)); got != wrongMember {
		t.Fatal("actor veto lost", got)
	}
}

func TestRequestedBoundariesPersistAcrossRevision(t *testing.T) {
	for _, x := range []string{"left", "right"} {
		for _, y := range []string{"top", "bottom"} {
			target := measuredDestination{Left: x == "left", Right: x == "right", Top: y == "top", Bottom: y == "bottom"}
			opposite := target
			opposite.Top, opposite.Bottom = target.Bottom, target.Top
			var bound relationMismatch
			if opposite.checkEdges([]string{x, y}, &bound) != wrongEffect || opposite.checkEdges(nil, &bound) != wrongEffect || target.checkEdges(nil, &bound) != "" {
				t.Fatal(x, y, bound)
			}
			if opposite.checkEdges(nil, nil) != "" || target.checkEdges([]string{x, x}, nil) != unverifiedChange || target.checkEdges([]string{"outside"}, nil) != unverifiedChange {
				t.Fatal("invalid edge authority")
			}
		}
	}
}
