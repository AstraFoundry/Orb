package cascade

import (
	"strings"
	"testing"
)

func TestSpokenVetoAfterFailedRepair(t *testing.T) {
	e := &taskEvidence{Attempts: []taskAttempt{
		{Cause: noTarget, Detail: editIssueDetail(noTarget), Rejected: &rejectedTravel{"c1", "c3", wrongDistance}},
	}}
	ctx := e.context()
	if strings.Contains(ctx, noTarget) || strings.Contains(ctx, wrongDistance) || !strings.Contains(ctx, editIssueDetail(noTarget)) || !strings.Contains(ctx, editIssueDetail(wrongDistance)) || !strings.Contains(ctx, "c3") {
		t.Fatal("the failed repair must not erase the measured veto or reveal diagnostic codes")
	}
	if a := e.Attempts[0]; a.Cause != noTarget || a.Rejected.Issue != wrongDistance {
		t.Fatal("speech changed planning evidence")
	}
}

func TestOccupancyProjection(t *testing.T) {
	r := &rejectedTravel{"c1", "c2", targetOccupied}
	e := &taskEvidence{Attempts: []taskAttempt{{Stage: "planning", Status: "failed", Rejected: r}}}
	if o := e.occupiedOffset(); o == nil || o.Above != 1 || o.Below != 0 {
		t.Fatal(o)
	}
	r.From, r.To = "aa2", "z1"
	if o := e.occupiedOffset(); o == nil || o.Left != 1 || o.Below != 1 {
		t.Fatal(o)
	}
	r.Issue = blockedPath
	if e.occupiedOffset() != nil {
		t.Fatal("invented occupant")
	}
}

func TestOnlyLastConfirmedMotionGetsMeasuredContext(t *testing.T) {
	g := gridFromGeometry(placementBase)
	start, ok := newObjectCatalog(`{"strokes":[{"row":2,"color":"orange","symbols":"☂☂☀"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 1, Cell: "b2"})
	if !ok {
		t.Fatal("move")
	}
	e := drawingEffect{Layer: 1, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	plan := &canvasPlan{objects: current}
	state := canvasState{Recent: []drawingEffect{e, e}, Layers: []canvasLayer{{Number: 1, plan: plan}}, Committed: plan}
	got := state.spokenHistory()
	m := got[1].Spatial
	if m == nil || !m.Closer || len(m.Neighbors) != 1 || m.Neighbors[0] != "b1" || got[0].Spatial != nil || state.Recent[1].Spatial != nil {
		t.Fatalf("wrong spatial claim %+v", m)
	}
	state.Uncertain = true
	if state.measuredContext(e) != nil {
		t.Fatal("unconfirmed facts")
	}
	state.Uncertain = false
	state.Committed = &canvasPlan{objects: current}
	if state.measuredContext(e) != nil {
		t.Fatal("reused older revision")
	}
	state.Committed = plan
	plan.objects = start
	if state.measuredContext(e) != nil {
		t.Fatal("member no longer at destination")
	}
	e.Changes = memberChanges(current.Objects, start.Objects, nil)
	if m := state.measuredContext(e); m == nil || m.Closer {
		t.Fatal("swapped endpoints")
	}
}
