package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestMemberMissingEnvelopeSharesOneRepair(t *testing.T) {
	c, ok := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	if !ok {
		t.Fatal("fixture")
	}
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Move the umbrella to the top of its column."}}
	const edit = `{"id":4,"cell":"b2"}`
	const accept = `{"authority":"unconditional","decision":"accept"}`
	const invalid = "missing private data"
	for _, tc := range []struct {
		name           string
		edits, reviews []string
		first, issue   string
	}{
		{"missing planner envelope", []string{invalid, edit}, []string{accept}, invalidProposal, ""},
		{"missing review envelope", []string{edit}, []string{"", accept}, unverifiedChange, ""},
		{"only one repair", []string{invalid, edit}, []string{invalid}, invalidProposal, unverifiedChange},
		{"still no decision", []string{edit}, []string{invalid, invalid}, unverifiedChange, unverifiedChange},
		{"review still vetoes", []string{edit}, []string{invalid, `{"authority":"unconditional","decision":"wrong_direction"}`}, unverifiedChange, wrongDirection},
		{"no retry on invalid structured decision", []string{edit}, []string{`{"authority":"unconditional","decision":"accept","extra":1}`}, "", unverifiedChange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{objectVerdicts: tc.reviews}
			for _, body := range tc.edits {
				m.script = append(m.script, []llm.Delta{{Done: true, Text: body}})
			}
			s := session{provider: &Provider{model: m}}
			sketch := &inkStream{grid: c.grid}
			patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, sketch)
			if err != nil || sketch.attempted || sketch.repairAttempted != (tc.first != "") || patch.firstIssue != tc.first || patch.issue != tc.issue || (patch.next != nil) != (tc.issue == "") || len(m.objectChecks) != len(tc.reviews) || len(m.requests()) != len(tc.edits) {
				t.Fatalf("first=%s last=%s edits=%d checks=%d err=%v", patch.firstIssue, patch.issue, len(m.requests()), len(m.objectChecks), err)
			}
			for _, requests := range [][]llm.Request{m.requests(), m.objectChecks} {
				if len(requests) != 2 {
					continue
				}
				a, b := requests[0], requests[1]
				if len(b.Tools) != 1 || !b.RequireTool || a.Tools[0].Name != b.Tools[0].Name || a.Messages[1].Content != b.Messages[1].Content || a.MaxTokens != b.MaxTokens || strings.Contains(b.Messages[0].Content, invalid) {
					t.Fatal("repair altered scope, projection, budget, or leaked raw text")
				}
			}
		})
	}
}

func TestStepReviewMatchesPlannerFrameAndAuditsCrossings(t *testing.T) {
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":4,"columns":5`, 1))
	start, ok := newObjectCatalog(`{"strokes":[{"row":4,"symbols":"☀☀  ☁","color":"blue"},{"row":3,"symbols":"  ☂  ","color":"green"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 1, Cell: "a3"})
	if !ok {
		t.Fatal("first move")
	}
	e := drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, frame: g, plan: &canvasPlan{delegated: true, layer: 2, Request: "Next turn.", Design: "Advance the next weather marker."}, recent: []drawingEffect{e}}
	original := slices.Clone(current.Objects)
	plan := task.stepRequest().Messages[1].Content
	for _, tc := range []struct {
		patch     string
		right, up int
		crossing  []stepCrossing
	}{
		{`{"id":2,"cell":"b3"}`, 0, 2, []stepCrossing{{"b2", true}}},
		{`{"id":2,"cell":"d3"}`, 2, 2, []stepCrossing{{"c2", false}}},
		{`{"id":3,"cell":"c3"}`, -2, 2, []stepCrossing{{"d2", true}}},
	} {
		patch, issue := task.validatePatch([]byte(tc.patch), g)
		if issue != "" {
			t.Fatal(issue)
		}
		data, err := task.reviewStep(task.preview(patch))
		if err != nil {
			t.Fatal(err)
		}
		var observed struct {
			stepState
			Proposal stepCandidate `json:"proposed_change"`
		}
		if err := json.Unmarshal(data, &observed); err != nil {
			t.Fatal(err)
		}
		m := observed.Proposal
		if m.Right != tc.right || m.Up != tc.up || !slices.Equal(m.Between, tc.crossing) || len(observed.Recent) != 1 || observed.Recent[0].ID != 1 || m.ID == 1 || !strings.Contains(string(data), `"paint":{"color":"green"}`) || !strings.Contains(string(data), `"paint":{"color":"blue"}`) || strings.Contains(string(data), `"parallel_moves"`) {
			t.Fatalf("incorrect review frame %s", data)
		}
		var a, b map[string]json.RawMessage
		if json.Unmarshal([]byte(plan), &a) != nil || json.Unmarshal(data, &b) != nil {
			t.Fatal("invalid planning or review payload")
		}
		delete(b, "proposed_change")
		encodedA, _ := json.Marshal(a)
		encodedB, _ := json.Marshal(b)
		if string(encodedA) != string(encodedB) {
			t.Fatal("planner and verifier disagree on scene or instructions")
		}
	}
	if !slices.Equal(original, current.Objects) {
		t.Fatal("projection mutated catalog")
	}
	task.recent = append(task.recent, drawingEffect{Action: "replace", Layer: 2})
	if len(task.stepState().Recent) > 0 {
		t.Fatal("reused obsolete member identities")
	}
}

func TestConditionalMemberFailureSurvivesRestart(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"member","subject":"Move the umbrella to A1 only if vacant."}`}},
		{{Done: true, Text: `{"id":4,"blocked_cell":"a1"}`}},
		{{Done: true, Text: "A1 was occupied so nothing moved."}},
		{{Done: true, Text: `{"decision":"release"}`}},
	}}
	var saved []byte
	p := NewCustom(m, new(fakeEar), fakeSpeech{})
	p.Continuation = NewContinuation(nil, func(data []byte) { saved = slices.Clone(data) })
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	s := ss.(*session)
	s.mu.Lock()
	s.recordCanvas(&response{nextInk: "private-grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("private-grid", 0))
	s.recordCanvas(&response{nextInk: "private-items", contours: iconLayout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed}}, readyAck("private-items", 0))
	s.mu.Unlock()
	if err := s.SendText("Put the umbrella on A1 only if free. Do not replace anything."); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	selector := m.requests()[0].Tools[0]
	props := selector.Parameters["properties"].(map[string]any)
	modes := props["mode"].(map[string]any)["enum"].([]string)
	draw := props["drawing"].(map[string]any)["properties"].(map[string]any)
	edits := draw["edit"].(map[string]any)["enum"].([]string)
	if !slices.Contains(modes, "member") || slices.Contains(edits, "edit_object") {
		t.Fatal("ambiguous member routes")
	}
	state, result := s.canvasFacts()
	if result == nil || result.Status != "failed" || state.Committed.objects.Objects[3].Cell != "b1" || len(m.objectChecks) != 0 {
		t.Fatal("blocked destination changed the scene or escalated to semantic review")
	}
	restored := NewContinuation(saved, nil)
	next := new(response)
	restored.take(next)
	if next.evidence == nil || len(next.evidence.Attempts) != 1 {
		t.Fatal("missing historical failure")
	}
	a := next.evidence.Attempts[0]
	if !a.Historical || a.Request != "" || a.Rejected == nil || *a.Rejected != (rejectedTravel{"b1", "a1", targetOccupied}) {
		t.Fatalf("invalid blocked outcome %+v", a)
	}
}

func TestNamedVacancyAfterPeerMovement(t *testing.T) {
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":3,"columns":4`, 1))
	start, ok := newObjectCatalog(`{"strokes":[{"row":3,"symbols":"★   ","color":"red"},{"row":3,"symbols":"  ☂ ","color":"blue"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 1, Cell: "a2"})
	if !ok {
		t.Fatal("first move")
	}
	e := drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, frame: g, plan: &canvasPlan{layer: 2, Request: "Slide the umbrella to C2."}, recent: []drawingEffect{e}, recovery: &objectRecovery{Before: start}}
	req := task.editRequest(1, nil)
	props := req.Tools[0].Parameters["properties"].(map[string]any)
	for _, key := range []string{"distance", "shift", "relation", "to_id", "blocked_cell", "source_cell", "delete"} {
		if _, present := props[key]; !present {
			t.Fatalf("removed %s based on a named address", key)
		}
	}
	if props["id"] == nil || props["cell"] == nil || props["cell"].(map[string]any)["enum"] != nil {
		t.Fatal("cell choices depend on words rather than catalog geometry")
	}
	for _, raw := range []string{
		`{"id":2,"cell":"c2"}`,
		`{"id":2,"shift":"up","distance":1}`,
		`{"id":2,"relation":"right","to_id":1,"gap":1}`,
	} {
		model := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: raw}}}}
		s := session{provider: &Provider{model: model}}
		patch, err := s.planObject(t.Context(), req, task, &inkStream{grid: g})
		if err != nil || patch.next == nil || !patch.change.translateInk || patch.next.Objects[0] != current.Objects[0] || patch.next.Objects[1].Cell != "c2" || len(model.objectChecks) != 1 || len(model.requests()) != 1 {
			t.Fatalf("invalid bound move %s (%s, %v)", raw, patch.issue, err)
		}
	}
	for _, raw := range []string{
		`{"id":2,"shift":"up","distance":2}`,
		`{"id":2,"cell":"a3"}`,
		`{"id":2,"cell":"c2","shift":"up","distance":1}`,
		`{"id":2,"shift":"up","distance":1,"delete":true}`,
		`{"id":2,"shift":"up","distance":1,"color":"green"}`,
		`{"id":2,"shift":"up","distance":1,"undo_previous":true}`,
		`{"id":2,"shift":"up","distance":1,"source_cell":"a2"}`,
		`{"id":2,"relation":"right","to_id":1}`,
	} {
		requireRejectedEdit(t, task, raw)
	}
	if !slices.Equal(current.Objects, []inkObject{*e.Changes[0].After, start.Objects[1]}) {
		t.Fatal("mutated catalog")
	}
	task.plan.Request = "Move the one at A2 down a cell."
	props = task.editRequest(1, nil).Tools[0].Parameters["properties"].(map[string]any)
	if props["shift"] == nil || props["source_cell"] == nil || props["distance"] == nil {
		t.Fatal("a named occupied source is not a vacancy")
	}
}
