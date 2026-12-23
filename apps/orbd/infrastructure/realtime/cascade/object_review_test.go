package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestObjectReviewIsVetoOnly(t *testing.T) {
	const first = `{"source_cell":"b1","cell":"b2"}`
	const correction = `{"source_cell":"a1","cell":"c1"}`
	for _, tc := range []struct {
		name              string
		verdicts          []string
		firstIssue, issue string
		checks            int
		wantID            int
	}{
		{"valid", []string{`{"authority":"unconditional","decision":"accept"}`}, "", "", 1, 4},
		{"veto then correction", []string{`{"authority":"unconditional","decision":"wrong_member"}`, `{"authority":"unconditional","decision":"accept"}`}, wrongMember, "", 2, 3},
		{"budget exhausted", []string{`{"authority":"unconditional","decision":"inconsistent_step"}`, `{"authority":"unconditional","decision":"wrong_effect"}`}, inconsistentStep, wrongEffect, 2, 0},
		{"malformed", []string{`{"authority":"unconditional","decision":"accept","id":3}`}, "", unverifiedChange, 1, 0},
		{"veto cannot edit", []string{`{"authority":"unconditional","decision":"wrong_member","cell":"c1"}`}, "", unverifiedChange, 1, 0},
		{"unsupported verdict", []string{`{"decision":"allow"}`}, "", unverifiedChange, 1, 0},
		{"duplicate verdict", []string{`{"decision":"wrong_member","authority":"unconditional","decision":"accept"}`}, "", unverifiedChange, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
			if !ok {
				t.Fatal("invalid layout")
			}
			original := slices.Clone(c.Objects)
			m := &scriptModel{objectVerdicts: tc.verdicts, script: [][]llm.Delta{
				{{Done: true, Text: first}}, {{Done: true, Text: correction}},
			}}
			s := &session{provider: &Provider{model: m}}
			history := &taskEvidence{Gap: 1, Attempts: []taskAttempt{{Request: "Advance the weather cycle", Operation: "edit_object", Status: "confirmed", Effect: "translate"}}}
			task := objectTask{catalog: c, plan: &canvasPlan{Request: "Keep going."}, evidence: history}
			sketch := &inkStream{grid: c.grid}
			patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, sketch)
			if err != nil || patch.issue != tc.issue || patch.firstIssue != tc.firstIssue || patch.focus != tc.wantID || (patch.next == nil) != (tc.wantID == 0) || len(m.objectChecks) != tc.checks || len(m.requests()) != tc.checks || sketch.attempted || !slices.Equal(c.Objects, original) {
				t.Fatalf("issue %q/%q, focus %d, checks %d, err %v", patch.firstIssue, patch.issue, patch.focus, len(m.objectChecks), err)
			}
			for i, req := range m.objectChecks {
				if !req.RequireTool || len(req.Tools) != 1 || req.Tools[0].Name != verifyObjectTool {
					t.Fatal("review gained an action")
				}
				var data struct {
					Proposed editPreview   `json:"proposed_change"`
					History  *taskEvidence `json:"task_history"`
				}
				if json.Unmarshal([]byte(req.Messages[1].Content), &data) != nil || data.History == nil || data.History.Gap != 1 || len(data.Proposed.Changes) != 1 {
					t.Fatal("missing measured effect or task history")
				}
				got := data.Proposed.Changes[0]
				if got.Before == nil || got.After == nil || got.Before.ID != got.After.ID || i == 0 && (got.Before.Cell != "b1" || got.After.Cell != "b2" || got.Up != 1) || i == 1 && (got.Before.Cell != "a1" || got.After.Cell != "c1" || got.Right != 2) {
					t.Fatal("incorrect projected change", got)
				}
			}
		})
	}
}

func TestObjectIssueSurvivesRepair(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	grid := gridFromGeometry(placementBase)
	grid.occupied = map[string]gridMember{"2,1": {Symbol: "⋆"}}
	task := objectTask{catalog: c, frame: grid, plan: &canvasPlan{Request: "Choose another step."}, recovery: &objectRecovery{Before: c}}
	if cells := task.vacantCells(); !slices.Equal(cells, []string{"c1"}) {
		t.Fatal("inaccurate free cells", cells)
	}
	for _, tc := range []struct{ move, issue string }{
		{`{"id":4,"cell":"b1"}`, noChange},
		{`{"id":4,"cell":"a2"}`, ""},
		{`{"id":4,"cell":"b2"}`, ""},
		{`{"id":4,"cell":"b3"}`, invalidPosition},
		{`{"id":4,"color":"private-proposal"}`, invalidStyle},
		{`{"id":4,"symbol":"abc"}`, invalidGeometry},
		{`{"id":4,"delete":true,"color":"blue"}`, invalidRemoval},
		{`{"id":4,"color":"blue","undo_previous":true}`, invalidReversal},
		{`{"id":4,"unexpected":"private-proposal"}`, invalidProposal},
		{`{}`, noTarget},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: tc.move}}, {{Done: true, Text: `{}`}}}}
		s := &session{provider: &Provider{model: m}}
		patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: grid})
		if tc.issue == "" {
			if err != nil || patch.next == nil || patch.issue != "" || len(m.requests()) != 1 || len(m.objectChecks) != 1 {
				t.Fatal("stack did not reach independent review", patch.issue)
			}
			continue
		}
		if tc.issue == noTarget {
			if err != nil || patch.next != nil || patch.firstIssue != "" || patch.issue != noTarget || len(m.requests()) != 1 || len(m.objectChecks) != 0 {
				t.Fatal("no-action decision was retried")
			}
			continue
		}
		if err != nil || patch.next != nil || patch.firstIssue != tc.issue || patch.issue != noTarget || len(m.requests()) != 2 || len(m.objectChecks) != 0 {
			t.Errorf("%s got %q and %q (%v)", tc.move, patch.firstIssue, patch.issue, err)
			continue
		}
		detail := editIssueDetail(tc.issue)
		got := m.requests()[1].Messages[0].Content
		if detail == "" || !strings.Contains(got, detail) || strings.Contains(got, "private-proposal") {
			t.Fatal("missing or unbounded validator feedback")
		}
	}
	if editIssueDetail("private-proposal") != "" {
		t.Fatal("unbounded rejection reason")
	}
}

func TestObjectSeparatesGlyphIdentityFromPaint(t *testing.T) {
	c, ok := newObjectCatalog(`{"strokes":[{"row":2,"symbols":"♟  ","color":"white"}]}`, gridFromGeometry(placementBase))
	if !ok {
		t.Fatal("fixture")
	}
	next, _, ok := c.apply(objectDelta{ID: 1, Cell: "a2"})
	if !ok {
		t.Fatal("fixture move")
	}
	history := drawingEffect{Action: "translate", Animated: true, Changes: memberChanges(c.Objects, next.Objects, nil)}
	for _, v := range []any{c, describeMembers(c), history.spokenEffect()} {
		data, err := json.Marshal(v)
		if err != nil || !strings.Contains(string(data), `"unicode_name":"BLACK CHESS PAWN"`) || !strings.Contains(string(data), `"paint":{"color":"white"}`) {
			t.Fatal("variant or paint lost", string(data), err)
		}
	}
	if c.Objects[0].Color != "white" || c.Objects[0].Cell != "a1" {
		t.Fatal("mutated original catalog")
	}
}

func TestObjectVetoCannotExpandAuthority(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Move the next marker."}, allowApplied: true}
	const rejected = `{"id":4,"cell":"b2"}`
	for _, repair := range []string{rejected, `{"id":3,"delete":true}`, `{"id":3,"color":"red"}`, `{"already_applied":true}`} {
		m := &scriptModel{objectVerdicts: []string{`{"authority":"unconditional","decision":"inconsistent_step"}`}, script: [][]llm.Delta{
			{{Done: true, Text: rejected}}, {{Done: true, Text: repair}},
		}}
		s := &session{provider: &Provider{model: m}}
		patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: c.grid})
		if err != nil || patch.next != nil || patch.firstIssue != inconsistentStep || len(m.objectChecks) != 1 || len(m.requests()) != 2 {
			t.Fatalf("repair crossed veto boundary: %q %v", repair, err)
		}
	}
}
