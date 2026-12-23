package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestObservedStackUsesStableIdentity(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, _ := newObjectCatalog(iconLayout, g)
	stacked, _, ok := c.apply(objectDelta{ID: 4, Cell: "a1"})
	if !ok {
		t.Fatal("stack")
	}
	state := canvasState{Layers: []canvasLayer{
		{Number: 1, key: "private-lower", Members: describeMembers(c), plan: &canvasPlan{objects: c}},
		{Number: 2, key: "private-top", Members: describeMembers(stacked), plan: &canvasPlan{objects: stacked}},
	}}
	task := objectTask{catalog: stacked, frame: g, observed: observeLayout(&state, 2), plan: &canvasPlan{delegated: true, layer: 2}}
	req := task.stepRequest()
	props := req.Tools[0].Parameters["properties"].(map[string]any)
	if _, restricted := props["cell"].(map[string]any)["enum"]; restricted || slices.Contains(props["source_cell"].(map[string]any)["enum"].([]string), "a1") {
		t.Fatal("offered ambiguous origin or restricted destinations")
	}
	var view stepState
	raw := req.Messages[1].Content
	if err := json.Unmarshal([]byte(raw), &view); err != nil || view.Layout == nil || len(view.Layout.Layers) != 2 || len(view.Layout.Layers[0].Members) != 4 || len(view.Layout.Layers[1].Members) != 0 || len(view.Members) != 4 || strings.Contains(raw, "private-") {
		t.Fatal("layout missing, duplicated or exposed a binding", err)
	}
	if task.bindStep([]byte(`{"source_cell":"a1","cell":"c2"}`)) != nil {
		t.Fatal("selected an arbitrary object")
	}
	move := task.bindStep([]byte(`{"id":3,"cell":"c2"}`))
	p, issue := task.validatePatch(move, g)
	if issue != "" || p.next.Objects[2].Cell != "c2" || p.next.Objects[3].Cell != "a1" || stacked.Objects[2].Cell != "a1" {
		t.Fatal("occluded edit", issue)
	}
	state.Uncertain = true
	if observeLayout(&state, 2) != nil || len(state.Layers[1].Members) != 4 {
		t.Fatal("stale evidence or mutation")
	}
}

func TestDelegatedLinkedEffectMustAccountForEveryRemoval(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, _ := newObjectCatalog(iconLayout, g)
	task := objectTask{catalog: c, frame: g, plan: &canvasPlan{delegated: true, layer: 2}}
	for _, raw := range []string{
		`{"edits":[{"id":4,"cell":"a1"},{"id":3,"delete":true}]}`,
		`{"edits":[{"id":4,"cell":"a1"},{"id":3,"cell":"b1"}]}`,
	} {
		p, issue := task.validatePatch(task.bindStep([]byte(raw)), g)
		if issue != "" || p.next == nil || len(c.Objects) != 4 || c.Objects[3].Cell != "b1" {
			t.Fatal("bad transition", issue)
		}
		data, err := task.reviewStep(task.preview(p))
		var v struct {
			Transition editPreview `json:"simultaneous_change"`
		}
		if err != nil || json.Unmarshal(data, &v) != nil || len(v.Transition.Changes) != 2 {
			t.Fatal("partial review", err)
		}
	}
	for _, raw := range []string{
		`{"edits":[{"id":4,"cell":"c1"},{"id":3,"delete":true}]}`,
		`{"edits":[{"id":4,"delete":true},{"id":3,"delete":true}]}`,
		`{"edits":[{"id":4,"cell":"a1"},{"id":3,"color":"red"}]}`,
		`{"edits":[{"id":4,"cell":"a1"},{"id":3,"delete":true},{"id":2,"delete":true}]}`,
	} {
		if _, issue := task.validatePatch([]byte(raw), g); issue == "" {
			t.Fatalf("authority leak %s", raw)
		}
	}
}

func TestConflictingDisplayProjectionRetiresCertainty(t *testing.T) {
	s := &session{}
	r := &response{nextInk: "v", canvasCall: "call", drawing: &canvasPlan{}, projection: strings.Repeat("a", 64)}
	s.acceptCanvasReceipt(r, "call", `{"status":"ink_ready","finish":true,"id":"v","seq":0,"projection":"`+strings.Repeat("b", 64)+`"}`)
	s.acceptCanvasReceipt(r, "call", readyAck("v", 0))
	if !s.canvas.Uncertain || r.result == nil || r.result.Status != "unknown" || r.result.Reason != "invalid_receipt" || len(s.canvas.Layers) != 0 || s.canvas.Committed != nil {
		t.Fatal("conflicting receipt published a scene", r.result)
	}
}

func TestRejectedProposalKeepsOriginalStackAsEvidence(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	stacked, _, _ := c.apply(objectDelta{ID: 4, Cell: "a1"})
	p := &rejectedTravel{"a2", "a1", wrongDirection}
	v := measureProposal(stacked, p)
	if v == nil || len(v.Origin) != 1 || len(v.Target) != 2 || v.Target[0].Symbol != "★" || v.Target[1].Symbol != "☂" || v.Target[1].ID != 0 || v.Target[0].Paint.Color != "blue" {
		t.Fatal(v)
	}
	stacked.Objects[2].Color = "red"
	if v.Target[0].Paint.Color != "blue" {
		t.Fatal("mutated attempt evidence")
	}
	if measureProposal(stacked, &rejectedTravel{"b1", "a1", wrongMember}) != nil || measureProposal(stacked, &rejectedTravel{"a2", "z9", wrongEffect}) != nil {
		t.Fatal("invented position")
	}
	if w := measureProposal(stacked, &rejectedTravel{"a2", "b1", wrongDistance}); w == nil || w.Target == nil || len(w.Target) > 0 {
		t.Fatal("lost empty destination")
	}
}

func TestFinalStrokeRequiresDisplayEvidence(t *testing.T) {
	for _, reply := range []string{readyAck("v", 0), attestedAck("v", 0, "")} {
		s := &session{}
		r := &response{canvasCall: "call", nextInk: "v", drawing: &canvasPlan{}, projection: strings.Repeat("a", 64)}
		s.acceptCanvasReceipt(r, "call", reply)
		if !s.canvas.Uncertain || s.canvas.Committed != nil || r.result == nil || r.result.Status != "unknown" || r.result.Reason != "invalid_receipt" {
			t.Fatal("missing evidence published a scene", r.result)
		}
	}
}

func TestExplicitNoActionAndNestedAuthorization(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, _ := newObjectCatalog(iconLayout, g)
	for _, delegated := range []bool{false, true} {
		task := objectTask{frame: g, catalog: c, plan: &canvasPlan{delegated: delegated}}
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: "{ }"}}, {{Done: true, Text: `{"id":4,"cell":"a1"}`}}}}
		s := session{provider: &Provider{model: m}}
		p, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: g})
		if err != nil || p.next != nil || p.issue != noTarget || len(m.requests()) != 1 {
			t.Fatal("reconsidered a refusal", err, p.issue)
		}
		if delegated {
			for _, raw := range []string{`{"edits":[{"ids":[2,3],"cell":"b2"}]}`, `{"edits":[{"id":2,"cell":"b2"},{"id":3,"cell":"b2","color":""}]}`, `{"ids":[2,3],"cell":"b2"}`} {
				if _, issue := task.validatePatch([]byte(raw), g); issue == "" {
					t.Fatal("accepted broader fields", raw)
				}
			}
		}
	}
}

func TestObservedFreeBoundsMatchOddAndEvenExtents(t *testing.T) {
	var o inkObject
	if !o.measure("113,282 240,282 240,388 113,388 113,282") {
		t.Fatal("fixture")
	}
	m := describeMembers(&objectCatalog{Objects: []inkObject{o}})[0]
	if m.Bounds == nil || *m.Bounds != (freeBounds{113, 282, 240, 388}) {
		t.Fatal(m.Bounds)
	}
	o.Cell = "c2"
	if o.freeBounds() != nil {
		t.Fatal("mixed coordinate frames")
	}
}
