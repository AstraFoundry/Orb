package cascade

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
)

func TestOutcomeRestartDoesNotRestoreAuthority(t *testing.T) {
	var data []byte
	d := NewContinuation(nil, func(b []byte) { data = b })
	s := session{provider: &Provider{Continuation: d}}
	r := &response{input: "private request", drawing: &canvasPlan{Edit: "edit_object"}, priorInk: "private key", result: &drawingResult{Status: "failed"}, editIssue: targetOccupied, rejectedStep: &rejectedTravel{"d2", "d3", targetOccupied}}
	d.take(r)
	s.rememberDrawing(r)
	if len(data) == 0 || strings.Contains(string(data), "private") {
		t.Fatalf("unexpected persistence: %s", data)
	}
	saved := data
	fresh := NewContinuation(data, nil)
	next := new(response)
	recent, command := fresh.take(next)
	if len(recent) != 0 || command.request != "" || next.previousTask.valid() || fresh.canvas.mark != "" || next.evidence == nil || len(next.evidence.Attempts) != 1 {
		t.Fatal("wrong restored authority or missing result")
	}
	a := next.evidence.Attempts[0]
	if !a.Historical || a.Request != "" || a.Rejected == nil || *a.Rejected != *r.rejectedStep || a.Status != "failed" {
		t.Fatal(a)
	}
	// Outliving the live ring must not renew a historical fact's expiry.
	for i := 0; i < 12; i++ {
		newer := &response{input: "aside"}
		d.take(newer)
		s.rememberAttempt(newer, taskAttempt{Operation: "recall", Status: "found"})
	}
	ev := d.evidenceAt(d.generation+1, time.Now())
	if len(ev.Attempts) != 9 || !ev.Attempts[0].Historical || string(saved) != string(data) {
		t.Fatal("service traffic lost or renewed blocked operation")
	}
	d.invalidateCanvas(r)
	if data == nil {
		t.Fatal("stale writer erased outcome")
	}
	d.invalidateCanvas(&response{generation: d.generation})
	if data != nil {
		t.Fatal("dispatch retained an old version")
	}
}
func TestCheckpointRejectsUntrustedOrExpiredRecords(t *testing.T) {
	now := time.Now()
	for _, c := range []movementCheckpoint{
		{At: now, From: "a1", To: "b1", Rejection: "untrusted provider output"},
		{At: now, From: "a1", To: "a1"}, {At: now, From: "a1", To: "opaque"},
		{At: now.Add(-outcomeLifetime), From: "a1", To: "b1"},
		{At: now.Add(time.Hour), From: "a1", To: "b1"},
	} {
		b, _ := json.Marshal(c)
		retired := false
		d := NewContinuation(b, func(data []byte) { retired = data == nil })
		if !retired || d.evidenceAt(1, now) != nil {
			t.Fatal("invalid checkpoint accepted", c)
		}
	}
}
func TestConfirmedOutcomeExpiresWithoutRenewal(t *testing.T) {
	now := time.Now()
	d := new(DesktopContinuation)
	r := &response{result: &drawingResult{Status: "confirmed"}, effect: drawingEffect{Action: "translate", Changes: []memberChange{{Before: &inkObject{ID: 1, Cell: "d2"}, After: &inkObject{ID: 1, Cell: "d4"}}}}}
	d.recordOutcome(r, taskAttempt{at: now, Status: "confirmed"})
	e := d.evidenceAt(1, now.Add(time.Hour))
	if e == nil || e.Attempts[0].Rejected != nil || !strings.Contains(e.Attempts[0].Detail, "d4") {
		t.Fatal(e)
	}
	if d.evidenceAt(2, now.Add(outcomeLifetime)) != nil {
		t.Fatal("renewed")
	}
}

func TestBoundMemberSelection(t *testing.T) {
	catalog, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	l := canvasLayer{Number: 2, key: "private", plan: &canvasPlan{objects: catalog}}
	state := canvasState{Layers: []canvasLayer{l}, Pending: &canvasPlan{}}
	raw := []byte(`{"mode":"member","subject":"slide the original one","correction":true}`)
	c, err := decodeTaskChoice(raw, state.stepLayer(), state.memberLayer())
	if err != nil || c.Layer != 2 || c.Edit != "edit_object" || c.delegated || c.Correction == nil || !*c.Correction {
		t.Fatalf("unbound correction %+v %v", c, err)
	}
	for _, bad := range []string{`{"mode":"member","subject":"x","activate_app":"Other"}`, `{"mode":"member","subject":"x","layer":1}`, `{"mode":"member","subject":"x","subject":"y"}`, `{"mode":"member"}`} {
		if _, err := decodeTaskChoice([]byte(bad), 2, 2); err == nil {
			t.Fatal(bad)
		}
	}
	for _, bad := range []canvasState{{Uncertain: true, Layers: []canvasLayer{l}}, {Layers: []canvasLayer{l, l}}, {}} {
		if _, err := decodeTaskChoice(raw, bad.stepLayer(), bad.memberLayer()); err == nil {
			t.Fatal("accepted ambiguous or unavailable layer")
		}
	}
}

func TestSafetyPauseCarriesFailureWithoutCommand(t *testing.T) {
	d := new(DesktopContinuation)
	r := &response{input: "private"}
	d.take(r)
	s := session{active: r, provider: &Provider{Continuation: d}}
	s.recordSelectionFailure(r, "unknown")
	next := new(response)
	d.take(next)
	if next.evidence == nil || !next.evidence.lastChangeFailed() || next.evidence.Attempts[0].Stage != "selection" || !strings.Contains(next.evidence.Attempts[0].Detail, "not confirmed") || strings.Contains(next.evidence.context(), "private") {
		t.Fatal(next.evidence)
	}
}

func TestHistoricalResponseSeparatesProposalFromCurrentState(t *testing.T) {
	c := movementCheckpoint{At: time.Now(), From: "b4", To: "b1", Rejection: targetOccupied}
	e := &taskEvidence{Attempts: []taskAttempt{c.reference()}}
	if !e.hasArchivedMovement() || e.latestRejection() != nil || !strings.Contains(e.context(), "b4") || !strings.Contains(e.context(), "b1") {
		t.Fatal(e)
	}
	e.Attempts = append(e.Attempts, taskAttempt{Operation: "edit_object", Status: "confirmed"})
	if e.hasArchivedMovement() {
		t.Fatal("archived proposal masked a newer confirmation")
	}
}

func TestNewMemberInstructionCannotCitePreviousMove(t *testing.T) {
	r := response{afterVisual: true, priorInk: "one"}
	s := canvasState{mark: "one"}
	recent := []drawingEffect{{Action: "translate"}}
	if r.canReportPriorEdit(&s, recent) {
		t.Fatal("offered stale completion for new placement")
	}
	correction := true
	r.correction = &correction
	if !r.canReportPriorEdit(&s, recent) {
		t.Fatal("lost fresh correction")
	}
	r.afterVisual = false
	if r.canReportPriorEdit(&s, recent) {
		t.Fatal("revived a stale recovery")
	}
	e := taskEvidence{Attempts: []taskAttempt{{Operation: "edit_object", Status: "failed"}, {Operation: "saved_memory", Status: "found"}}}
	if !e.lastChangeFailed() {
		t.Fatal("memory operation masked failed movement")
	}
}

func TestBlockedDestinationIsOnlyEvidence(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	for _, tc := range []struct {
		request, proposal  string
		delegated, blocked bool
	}{
		{"Use C2 if free.", `{"id":4,"blocked_cell":"c2"}`, false, true},
		{"Slide it onto the other mark if vacant.", `{"id":4,"blocked_cell":"c2"}`, false, true},
		// Record the actual proposed obstruction, even when the planner
		// referred to a different cell. This fact cannot authorize an edit.
		{"Use C2 if free.", `{"id":4,"blocked_cell":"a2"}`, false, true},
		{"Use B2 if free.", `{"id":4,"blocked_cell":"b2"}`, false, false},
		{"Use B1 if free.", `{"id":4,"blocked_cell":"b1"}`, false, false},
		{"Use C2 if free.", `{"id":99,"blocked_cell":"c2"}`, false, false},
		{"Use C2 if free.", `{"id":4,"blocked_cell":"c2","delete":true}`, false, false},
		{"Next.", `{"id":4,"blocked_cell":"c2"}`, true, false},
	} {
		task := objectTask{catalog: c, plan: &canvasPlan{Request: tc.request, delegated: tc.delegated}}
		patch, issue := task.validatePatch([]byte(tc.proposal), nil)
		if issue == "" || patch.args != "" || patch.next != nil || (issue == targetOccupied) != tc.blocked || (patch.rejectedStep != nil) != tc.blocked {
			t.Errorf("%+v produced %s %+v", tc, issue, patch)
		}
		var report struct {
			Cell string `json:"blocked_cell"`
		}
		if err := json.Unmarshal([]byte(tc.proposal), &report); err != nil {
			t.Fatal(err)
		}
		if tc.blocked && patch.rejectedStep != nil && *patch.rejectedStep != (rejectedTravel{"b1", report.Cell, targetOccupied}) {
			t.Fatal(*patch.rejectedStep)
		}
	}
}

func TestPreDispatchReplyIsReferenceOnly(t *testing.T) {
	for _, call := range []string{"", "dispatched"} {
		d := new(DesktopContinuation)
		s := session{provider: &Provider{Continuation: d}}
		r := &response{input: "Slide it if free.", mode: "ink", drawing: &canvasPlan{Edit: "edit_object"}, result: &drawingResult{Status: "failed"}, canvasCall: call}
		d.take(r)
		s.rememberDrawing(r)
		d.publish(r, []llm.Message{{Role: "user", Content: r.input}, {Role: "assistant", Content: "It stayed in place."}}, false)
		next := new(response)
		_, pending := d.take(next)
		if next.evidence == nil || len(next.evidence.Exchange) != map[bool]int{true: 2, false: 0}[call == ""] || next.evidence.Attempts[0].Status != "failed" || pending.request != "" {
			t.Fatalf("call=%q evidence=%+v pending=%+v", call, next.evidence, pending)
		}
		later := new(response)
		d.take(later)
		if len(later.evidence.Exchange) != 0 {
			t.Fatal("stale reply presented as immediate")
		}
	}
}

func TestHistoricalAnswerMustCarryRequestedEvidence(t *testing.T) {
	record := movementCheckpoint{At: time.Now(), From: "c3", To: "b1", Rejection: targetOccupied}
	for _, tc := range []struct {
		draft, verdict string
		release        bool
	}{
		{"It was never carried out.", `{"decision":"release","needs_endpoints":true}`, false},
		{"B1 was occupied.", `{"decision":"release","needs_endpoints":true}`, false},
		{"AC3 to B10 was blocked.", `{"decision":"release","needs_endpoints":true}`, false},
		{"C3 to B1 was blocked because B1 was occupied.", `{"decision":"release","needs_endpoints":true,"origin":"C3","destination":"B1"}`, true},
		{"Column three, row three to column two, row one was blocked.", `{"decision":"release","needs_endpoints":true,"origin":"c3","destination":"b1"}`, true},
		{"The reverse move was blocked.", `{"decision":"release","needs_endpoints":true,"origin":"b1","destination":"c3"}`, false},
		{"C3 to B1 happened.", `{"decision":"withhold","needs_endpoints":true}`, false},
		{"No.", `{"decision":"release","needs_endpoints":false}`, true},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Text: tc.verdict, Done: true}}}}
		s := session{provider: &Provider{model: m}, active: &response{evidence: &taskEvidence{Attempts: []taskAttempt{record.reference()}}}}
		ok, err := s.reviewDraft(t.Context(), "A follow-up", tc.draft)
		if err != nil || ok != tc.release {
			t.Fatalf("%q: %v %v", tc.draft, ok, err)
		}
	}
}
