package cascade

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestAdvanceRequiresOneConfirmedCollection(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	entry := canvasLayer{Number: 2, key: "private", plan: &canvasPlan{objects: c}}
	s := canvasState{Layers: []canvasLayer{entry}}
	const ok = `{"mode":"advance","subject":"Take the next weather turn."}`
	if s.stepLayer() != 2 {
		t.Fatal("no eligible collection")
	}
	if _, err := decodeSelection([]byte(ok), 0); err == nil {
		t.Fatal("accepted unavailable delegation")
	}
	for _, raw := range []string{`{"mode":"advance"}`, `{"mode":"advance","subject":"x","drawing":{"edit":"add_detail"}}`, `{"mode":"advance","subject":"x","activate_app":"Other"}`, `{"mode":"advance","subject":"x","subject":"y"}`} {
		if _, err := decodeSelection([]byte(raw), 2); err == nil {
			t.Fatal(raw)
		}
	}
	for _, other := range []canvasState{{Uncertain: true, Layers: s.Layers}, {Pending: &canvasPlan{}, Layers: s.Layers}, {Layers: []canvasLayer{entry, entry}}} {
		if other.stepLayer() != 0 {
			t.Fatal("offered an ambiguous step")
		}
	}
	task := objectTask{plan: &canvasPlan{delegated: true, Request: "Take the next weather turn."}, catalog: c}
	for _, raw := range []string{`{"id":4,"delete":true}`, `{"source_cell":"b1","cell":"b2","color":"blue"}`, `{"source_cell":"b1","cell":"b2","undo_previous":true}`, `{"source_cell":"b1","cell":"a1"}`, `{"source_cell":"unknown","cell":"b2"}`, `{"source_cell":"a1","cell":"a1"}`} {
		if _, issue := task.validatePatch([]byte(raw), nil); issue == "" {
			t.Fatal(raw)
		}
	}
}

func TestDelegatedTurnCannotAddOrReplace(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"advance","subject":"Take the next weather turn for the rain."}`}},
		{{Done: true, Text: `{"source_cell":"b1","cell":"b2"}`}},
	}}
	p := NewCustom(m, new(fakeEar), fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	s := ss.(*session)
	s.mu.Lock()
	s.recordCanvas(&response{nextInk: "private-grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("private-grid", 0))
	s.recordCanvas(&response{nextInk: "private-icons", contours: iconLayout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed}}, readyAck("private-icons", 0))
	s.mu.Unlock()
	if err := ss.SendText("You decide the rain's next move."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, ss, realtime.ToolCall)
	if !ev.TranslateInk || ev.PriorInk != "private-icons" || ev.RetireInk != "" {
		t.Fatal("wrong host binding")
	}
	if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	req := m.requests()[1]
	if len(req.Tools) != 1 || len(req.Tools[0].Parameters["properties"].(map[string]any)) != 2 || strings.Contains(req.Messages[1].Content, "private-") || len(m.objectChecks) != 1 {
		t.Fatal("unexpected authority")
	}
}

func TestDelegatedDestinationKeepsCatalogIdentity(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Slide the umbrella to B2.", delegated: true}}
	const move = `{"id":4,"cell":"b2"}`
	patch, issue := task.validatePatch([]byte(move), nil)
	if issue != "" || patch.focus != 4 || !patch.change.translateInk || patch.next.Objects[3].Cell != "b2" {
		t.Fatal("explicit destination conflicted with catalog identity", issue)
	}
	for _, bad := range []string{`{"id":4,"cell":"c1"}`, `{"id":4,"cell":"b2","color":"blue"}`, `{"id":4,"cell":"b2","delete":true}`, `{"id":4,"cell":"b2","undo_previous":true}`, `{"id":4,"cell":"b2","cell":"c1"}`} {
		if _, issue := task.validatePatch([]byte(bad), nil); issue == "" {
			t.Fatal(bad)
		}
	}
}

func TestOccupiedCellCannotRedirectOnRepair(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	for _, delegate := range []bool{false, true} {
		task := objectTask{catalog: c, plan: &canvasPlan{Request: "Only move onto the other marker if free.", delegated: delegate}, recovery: &objectRecovery{Before: c}}
		proposal := `{"id":4,"cell":"a1"}`
		if delegate {
			proposal = `{"source_cell":"b1","cell":"a1"}`
		}
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: proposal}}, {{Done: true, Text: `{"id":4,"cell":"c1"}`}}}}
		s := session{provider: &Provider{model: m}}
		patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: c.grid})
		if err != nil || patch.issue != targetOccupied || patch.next != nil || len(m.requests()) != 1 || len(m.objectChecks) != 0 {
			t.Fatal("offered an alternative to a blocked target", delegate, patch.issue, err)
		}
	}
	grid := gridFromGeometry(placementBase)
	grid.occupied = map[string]gridMember{"2,1": {Color: "blue", Symbol: "☂"}}
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Move the original instead."}, recovery: &objectRecovery{Added: &inkObject{Symbol: "☂", Cell: "b2"}, retire: "private-extra"}}
	for _, bad := range []string{`{"id":4,"cell":"c1","undo_previous":true}`, `{"id":3,"cell":"b2","undo_previous":true}`, `{"id":4,"cell":"c1"}`} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"id":4,"cell":"b2"}`}}, {{Done: true, Text: bad}}}}
		s := session{provider: &Provider{model: m}}
		patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: grid})
		if err != nil || patch.next != nil || patch.issue != targetOccupied || len(m.objectChecks) != 0 {
			t.Fatal("duplicate withdrawal changed source or destination", bad, patch.issue, err)
		}
	}
}

func TestDelegationDistinguishesRoleAndPaint(t *testing.T) {
	for _, tc := range []struct {
		name, line string
	}{
		{"shared", `{"strokes":[{"row":1,"color":"orange","symbols":"☂☂☀"}]}`},
		{"varied", `{"strokes":[{"row":1,"color":"orange","symbols":"☂ ☀"},{"row":2,"color":"mint","symbols":" ☂ "}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := newObjectCatalog(tc.line, gridFromGeometry(placementBase))
			if !ok {
				t.Fatal("fixture")
			}
			saved := slices.Clone(c.Objects)
			task := objectTask{catalog: c, plan: &canvasPlan{delegated: true, Request: "Choose a step for the orange sun."}}
			var view stepState
			if err := json.Unmarshal([]byte(task.stepRequest().Messages[1].Content), &view); err != nil || len(view.Members) != len(saved) {
				t.Fatal("missing members", err)
			}
			for i, o := range saved {
				m := view.Members[i]
				if m.Name == "" || m.Name != o.Name || m.Symbol != o.Symbol || m.Paint == nil || m.Paint.Color != o.Color || m.Cell != o.Cell {
					t.Fatal("lost role or actual paint", o, m)
				}
			}
			if !slices.Equal(c.Objects, saved) {
				t.Fatal("planning mutated paint")
			}
		})
	}
}

func TestMalformedStepRepairPreservesFullMovementSchema(t *testing.T) {
	g := gridFromGeometry(placementBase)
	start, ok := newObjectCatalog(`{"strokes":[{"row":2,"color":"orange","symbols":"☂☂☀"}]}`, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 1, Cell: "a2"})
	if !ok {
		t.Fatal("step")
	}
	e := drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	task := objectTask{catalog: current, frame: g, recent: []drawingEffect{e}, plan: &canvasPlan{layer: 2, delegated: true, Request: "Next weather step."}}
	req := task.stepRequest()
	if !strings.Contains(req.Messages[1].Content, `"from":"a1","to":"a2"`) {
		t.Fatal("missing confirmed movement")
	}
	for _, tc := range []struct{ raw, want string }{
		{`{"source_cell":"b1","cell":"b2"}`, ""},
		{`{}`, noTarget},
		{`{"choice":"2:b2"}`, invalidProposal},
		{`{"choice":"none"}`, invalidProposal},
		{`{"choice":"2:c2"}`, invalidProposal},
		{`{"choice":"2:b2","delete":true}`, invalidProposal},
		{`{"choice":"2:b2","choice":"none"}`, invalidProposal},
		{`{"id":2,"cell":"b2"}`, invalidProposal},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"id":2,"bogus":true}`}}, {{Done: true, Text: tc.raw}}}}
		s := session{provider: &Provider{model: m}}
		p, err := s.planObject(t.Context(), req, task, &inkStream{grid: g})
		if err != nil || p.firstIssue != invalidProposal || p.issue != tc.want || len(m.requests()) != 2 {
			t.Fatalf("%s: %+v %v", tc.raw, p, err)
		}
		if !reflect.DeepEqual(m.requests()[0].Tools, m.requests()[1].Tools) || m.requests()[0].Messages[1].Content != m.requests()[1].Messages[1].Content {
			t.Fatal("repair narrowed source or destination, or changed grounding")
		}
		if tc.want == "" {
			if p.next == nil || p.focus != 2 || p.next.Objects[1].Cell != "b2" || len(m.objectChecks) != 1 {
				t.Fatal("unverified repair")
			}
		} else if p.next != nil || len(m.objectChecks) != 0 {
			t.Fatal("unexpected change")
		}
	}

}

func TestSourceBindingUsesOnlyUniqueConfirmedOrigin(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	task := objectTask{catalog: c, plan: &canvasPlan{delegated: true}}
	if got := string(task.bindStep([]byte(`{"source_cell":"B1","cell":"b2"}`))); got != `{"id":4,"cell":"b2"}` {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"id":4,"cell":"b2"}`, `{"source_cell":"b1","id":4,"cell":"b2"}`, `{"source_cell":"b1","source_cell":"a1","cell":"b2"}`, `{"source_cell":"c1","cell":"b2"}`} {
		if task.bindStep([]byte(bad)) != nil {
			t.Fatal(bad)
		}
	}
	c.Objects[0].Cell = "b1"
	if task.bindStep([]byte(`{"source_cell":"b1","cell":"b2"}`)) != nil {
		t.Fatal("accepted ambiguous origin")
	}
}

// Scripted model decisions test that the harness carries one interpretation
// and one observed sequence across stages without interpreting the transcript.
func TestRepeatedRoundSharesSequenceAcrossSelectionPlanAndVeto(t *testing.T) {
	const rain = `{"mode":"advance","subject":"Rain team in the weather relay."}`
	const sun = `{"mode":"advance","subject":"Sun team in the weather relay."}`
	const layout = `{"strokes":[{"row":2,"color":"orange","symbols":"☂☂☀"}]}`
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: rain}}, {{Done: true, Text: `{"source_cell":"a1","cell":"a2"}`}},
		{{Done: true, Text: sun}}, {{Done: true, Text: `{"source_cell":"c1","cell":"c2"}`}},
		{{Done: true, Text: rain}}, {{Done: true, Text: `{"source_cell":"b1","cell":"b2"}`}},
	}}
	p := NewCustom(m, new(fakeEar), fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	s := ss.(*session)
	s.mu.Lock()
	s.recordCanvas(&response{nextInk: "private-grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("private-grid", 0))
	s.recordCanvas(&response{nextInk: "private-weather", contours: layout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed}}, readyAck("private-weather", 0))
	s.mu.Unlock()
	const again = "Now take the first leg for rain again."
	for _, line := range []string{"Take the first leg for rain.", "Now play the sun leg.", again} {
		if err := ss.SendText(line); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, ss, realtime.ToolCall)
		if !ev.TranslateInk || ev.RetireInk != "" {
			t.Fatal("did not move an existing relay marker")
		}
		if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
	}
	requests := m.requests()
	if len(requests) != 6 || len(m.objectChecks) != 3 {
		t.Fatal("missing selection, planning or independent veto")
	}
	want := []stepMotion{{1, "UMBRELLA", "a1", "a2"}, {3, "BLACK SUN WITH RAYS", "c1", "c2"}}
	for stage, req := range []llm.Request{requests[4], requests[5], m.objectChecks[2]} {
		var body struct {
			Progress sequenceProgress `json:"sequence"`
			Goal     *delegatedStep   `json:"resolved_goal"`
			Request  string           `json:"current_request"`
		}
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &body); err != nil {
			t.Fatal(err)
		}
		if body.Request != again || body.Progress.Layer != 2 || !slices.Equal(body.Progress.Recent, want) || !strings.Contains(req.Messages[0].Content, sequenceGrounding) {
			t.Fatalf("stage %d has inconsistent sequence %+v", stage, body)
		}
		if stage == 0 && body.Goal != nil || stage > 0 && (body.Goal == nil || *body.Goal != (delegatedStep{"advance_once_from_current", "Rain team in the weather relay."})) {
			t.Fatalf("stage %d has wrong authority %+v", stage, body.Goal)
		}
	}
	items := s.canvasSnapshot().Committed.objects.Objects
	if len(items) != 3 || items[0].Cell != "a2" || items[1].Cell != "b2" || items[2].Cell != "c2" {
		t.Fatal("new round changed earlier members")
	}
}

// A selector can decline or propose a prescribed edit even when a fresh
// step is available. The sequence is context, never retry authority.
func TestSequenceDoesNotPromotePassiveOrPrescribedSelection(t *testing.T) {
	grid := gridFromGeometry(placementBase)
	c, ok := newObjectCatalog(iconLayout, grid)
	if !ok {
		t.Fatal("fixture")
	}
	after, _, ok := c.apply(objectDelta{ID: 4, Cell: "b2"})
	if !ok {
		t.Fatal("movement")
	}
	plan := &canvasPlan{objects: after, delegated: true, Design: "Rain team", Request: "Take the next leg."}
	result := drawingEffect{Layer: 1, Action: "translate", Animated: true, Changes: memberChanges(c.Objects, after.Objects, nil)}
	const passive = `{"mode":"conversation"}`
	for _, tc := range []struct{ request, proposal, want string }{
		{"Hold the relay until I come back.", passive, "conversation"},
		{"Do not take another leg.", passive, "conversation"},
		{"What happened on the first leg?", passive, "conversation"},
		{"Could we restart from scratch?", passive, "conversation"},
		{"Replay the exact recorded motion from the initial scene. Do not choose a new move.", passive, "conversation"},
		{"Restart the sequence at its original layout, don't take a turn.", `{"mode":"member","subject":"Restore the umbrella's initial location."}`, "ink"},
		{"Restore the umbrella to its original place.", `{"mode":"member","subject":"Return the umbrella to B1."}`, "ink"},
	} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: tc.proposal}}}}
		s := session{provider: &Provider{model: m}, cfg: realtime.Config{Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}}, canvas: canvasState{
			mark: "private", Committed: plan, Recent: []drawingEffect{result},
			Layers: []canvasLayer{{Number: 1, key: "private", plan: plan, ObjectCount: len(after.Objects), Members: describeMembers(after)}},
		}}
		choice, err := s.selectTurn(t.Context(), []llm.Message{{Role: "user", Content: plan.Request}, {Role: "assistant", Content: "Moved."}, {Role: "user", Content: tc.request}}, &response{spokenInput: true})
		if err != nil || choice.Mode != tc.want || choice.delegated || len(m.requests()) != 1 || tc.want == "ink" && choice.Edit != "edit_object" {
			t.Fatalf("%s: unexpected escalation %+v %v", tc.request, choice, err)
		}
	}
}

// These proposals deliberately contradict the previous direction, role,
// and object choice. Repairs must preserve all independently valid options.
func TestDelegatedRepairDoesNotRankHistoricalChoices(t *testing.T) {
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2`, `"rows":4`, 1))
	const layout = `{"strokes":[{"row":4,"symbols":"★  ","color":"mint"},{"row":3,"symbols":" ★ ","color":"orange"},{"row":3,"symbols":"  ☀","color":"blue"}]}`
	start, ok := newObjectCatalog(layout, g)
	if !ok {
		t.Fatal("fixture")
	}
	current, _, ok := start.apply(objectDelta{ID: 1, Cell: "a2"})
	if !ok {
		t.Fatal("movement")
	}
	e := drawingEffect{Layer: 2, Action: "translate", Animated: true, Changes: memberChanges(start.Objects, current.Objects, nil)}
	for _, tc := range []struct{ name, request, source, target, paint string }{
		{"previous mover", "Have the mint star lead again. Pick its route.", "a2", "a3", "mint"},
		{"opposite direction", "Take the orange star's downhill turn.", "b2", "b1", "orange"},
		{"different glyph", "Choose a route for the blue sun.", "c2", "c3", "blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := objectTask{frame: g, catalog: current, recent: []drawingEffect{e}, plan: &canvasPlan{Request: tc.request, Design: tc.request, layer: 2, delegated: true}}
			id, ok := current.byCell(tc.source)
			if !ok {
				t.Fatal("fixture source", tc.source)
			}
			for _, veto := range []bool{false, true} {
				first := `{"bad":true}`
				var verdicts []string
				expected := invalidProposal
				if veto {
					first = `{"source_cell":"b2","cell":"b3"}`
					verdicts = []string{`{"decision":"wrong_direction"}`, `{"decision":"accept"}`}
					expected = wrongDirection
				}
				next, _ := json.Marshal(map[string]string{"source_cell": tc.source, "cell": tc.target})
				m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: first}}, {{Done: true, Text: string(next)}}}, objectVerdicts: verdicts}
				s := session{provider: &Provider{model: m}}
				patch, err := s.planObject(t.Context(), task.stepRequest(), task, &inkStream{grid: g})
				if err != nil || patch.firstIssue != expected || patch.issue != "" || patch.next == nil || patch.focus != id || len(m.requests()) != 2 || len(m.objectChecks) != max(1, len(verdicts)) {
					t.Fatalf("repair lost valid movement: %v %+v", err, patch)
				}
				if !reflect.DeepEqual(m.requests()[0].Tools, m.requests()[1].Tools) {
					t.Fatal("repair changed allowed options")
				}
				var review struct {
					stepState
					Proposal stepCandidate `json:"proposed_change"`
				}
				if err := json.Unmarshal([]byte(m.objectChecks[len(m.objectChecks)-1].Messages[1].Content), &review); err != nil {
					t.Fatal(err)
				}
				if review.Request != tc.request || review.Proposal.ID != id || review.Proposal.From != tc.source || review.Proposal.To != tc.target || len(review.Recent) != 1 || review.Recent[0].To != "a2" {
					t.Fatalf("unverified repair %+v", review)
				}
				if len(review.Members) != 3 || review.Members[id-1].Paint == nil || review.Members[id-1].Paint.Color != tc.paint || patch.next.Objects[id-1].Cell != tc.target || patch.next.Objects[id-1].Color != tc.paint {
					t.Fatal("changed paint or altered identity")
				}
			}
		})
	}
}
