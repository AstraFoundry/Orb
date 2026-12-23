package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Seed a model mistake through the ordinary addition path. Repair must
// select the original layer and retire the extra item in one submission.
// A later wrong-target correction must preserve the repaired placement.
func TestObjectRecoveryAcrossTurns(t *testing.T) {
	call := func(name, args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: name, ID: "proposal", Arguments: args}}}}
	}
	choose := func(body string) []llm.Delta { return call("select_context", `{"mode":"ink","drawing":{`+body+`}}`) }
	edit := choose(`"edit":"edit_object","layer":2`)
	model := &scriptModel{script: [][]llm.Delta{
		choose(`"edit":"add_separate","color":"multicolor"`), call(realtime.AnnotateScreen, placementBase),
		choose(`"edit":"add_detail","layer":1,"symbol_count":4`), call(realtime.AnnotateScreen, iconLayout),
		choose(`"edit":"add_detail","layer":1,"symbol_count":1`), call(realtime.AnnotateScreen, `{"strokes":[{"row":1,"column":2,"symbol":"☂","color":"blue"}]}`),
		edit, call("edit_object", `{"id":4,"cell":"b2","undo_previous":true}`),
		edit, call("edit_object", `{"id":3,"cell":"c1"}`),
		edit, call("edit_object", `{"id":2,"cell":"c1","undo_previous":true}`),
		edit, call("edit_object", `{"already_applied":2}`),
	}}
	p := NewCustom(model, new(fakeEar), fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	var prior, extra string
	for turn, request := range []string{"Make a grid", "Draw four icons", "Slide the umbrella up", "That made a copy. The original should have slid there.", "Move the star to C1.", "I meant the heart."} {
		if err := ss.SendText(request); err != nil {
			t.Fatal(err)
		}
		ev := waitEvent(t, ss, realtime.ToolCall)
		var packet inkPacket
		if json.Unmarshal([]byte(ev.Arguments), &packet) != nil || packet.Ink.ID == "" {
			t.Fatal("missing host binding")
		}
		if ev.TranslateInk != (turn >= 3) || turn >= 3 && (ev.PriorInk != prior || ev.InkBase != "") || turn == 3 && ev.RetireInk != extra || turn != 3 && ev.RetireInk != "" {
			t.Fatalf("wrong motion binding at step %d", turn)
		}
		if turn == 3 || turn == 5 {
			state, _ := ss.(*session).canvasFacts()
			if !state.Uncertain || turn == 3 && len(state.Layers) != 3 || turn == 5 && state.Committed.objects.Objects[2].Cell != "c1" {
				t.Fatal("published a correction before host confirmation")
			}
			requests := model.requests()
			payload := requests[len(requests)-1].Messages[1].Content
			if strings.Contains(payload, prior) || strings.Contains(payload, extra) || !strings.Contains(payload, `"recent_commands"`) || !strings.Contains(payload, `"recoverable"`) {
				t.Fatal("did not provide scoped facts")
			}
		}
		if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
		if turn == 2 {
			extra = packet.Ink.ID
		} else {
			prior = packet.Ink.ID
		}
		if turn == 3 || turn == 5 {
			state, _ := ss.(*session).canvasFacts()
			if len(state.Layers) != 2 || state.Layers[1].key != prior {
				t.Fatal("extra layer survived")
			}
			objects := state.Committed.objects.Objects
			if len(objects) != 4 || objects[3].ID != 4 || objects[3].Cell != "b2" || objects[3].Symbol != "☂" || objects[2].Cell != "a1" || objects[0].Cell != "a2" || turn == 5 && objects[1].Cell != "c1" {
				t.Fatalf("wrong object state: %v", objects)
			}
			effect := state.Recent[len(state.Recent)-1]
			if effect.Action != "translate" || !effect.Animated || effect.Restored != (turn == 5) || (effect.Retired != nil) != (turn == 3) || turn == 5 && len(effect.Changes) != 2 {
				t.Fatalf("wrong movement evidence: %v", effect)
			}
		}
	}
	// A repeated correction can refer to the earlier action without
	// replaying the move or publishing a new command receipt.
	before, _ := ss.(*session).canvasFacts()
	if err := ss.SendText("I meant the heart, not the star."); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	after, _ := ss.(*session).canvasFacts()
	if after.Pending != nil || after.Committed != before.Committed || after.mark != before.mark || len(after.Recent) != len(before.Recent) {
		t.Fatal("replayed an already completed correction")
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.reports) != 7 || !strings.Contains(model.reports[6].Messages[1].Content, `"past_action_only":true`) {
		t.Fatal("absent or ungrounded past action reply")
	}
}

func TestObjectRecoveryAuthorityV2(t *testing.T) {
	base := &canvasPlan{square: true, contours: placementBase}
	makePlan := func(raw string) *canvasPlan {
		p := &canvasPlan{square: true, baseLayer: 1, placement: base, contours: raw}
		p.objects = p.catalog()
		if p.objects == nil {
			t.Fatal("invalid fixture")
		}
		return p
	}
	source := makePlan(iconLayout)
	single := makePlan(`{"strokes":[{"row":1,"color":"blue","symbols":" ☂ "}]}`)
	state := canvasState{mark: "extra", Committed: single, Layers: []canvasLayer{
		{key: "base", plan: base}, {key: "source", plan: source, On: 1}, {key: "extra", plan: single, On: 1},
	}}
	recovery := state.objectRecovery(2)
	if recovery == nil || recovery.Added.Symbol != "☂" || recovery.retire != "extra" {
		t.Fatal("no reversible addition")
	}
	c := source.objects
	if _, ok := c.decodeCorrection([]byte(`{"undo_previous":true}`), nil); ok {
		t.Fatal("unavailable undo")
	}
	for _, raw := range []string{`{"undo_previous":true,"retire":"extra"}`, `{"undo_previous":true,"undo_previous":false}`, `{"id":1,"undo_previous":true,"delete":true}`, `{"id":4,"undo_previous":true,"cell":"a0"}`, `{"id":4,"undo_previous":true,"color":"green"}`} {
		if d, ok := c.decodeCorrection([]byte(raw), recovery); ok {
			if _, _, _, ok := c.corrected(d, recovery); ok {
				t.Fatalf("unsafe correction: %s", raw)
			}
		}
	}
	// An explicit withdrawal and translation can target an existing stack.
	// A condition prohibiting it still goes through the independent review.
	const overlay = `{"id":4,"undo_previous":true,"cell":"a1"}`
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "Withdraw the copy and place the original on top of the star."}, recovery: recovery}
	patch, issue := task.validatePatch([]byte(overlay), c.grid)
	if issue != "" || patch.next == nil || patch.change.retireInk != "extra" || !patch.change.translateInk || !slices.Equal(patch.next.Objects[:3], c.Objects[:3]) || patch.next.Objects[3].Cell != "a1" {
		t.Fatal("lost the scoped withdrawal or the underlying member", issue)
	}
	task.plan.Request = "Leave the star uncovered."
	requireRejectedEdit(t, task, overlay)
	for _, raw := range []string{`{"source_cell":"a1","cell":"c1"}`, `{"move_to_addition_from":"a1"}`} {
		if _, ok := patch.next.decodeCorrection([]byte(raw), recovery); ok {
			t.Fatal("ambiguous stack granted authority", raw)
		}
	}
	state.Uncertain = true
	if state.objectRecovery(2) != nil {
		t.Fatal("unverified version")
	}
	state.Uncertain = false
	state.mark = "base"
	if state.objectRecovery(2) != nil {
		t.Fatal("stale addition")
	}
	state.mark = "extra"
	state.Layers[2].plan = source
	if state.objectRecovery(2) != nil {
		t.Fatal("retired a collection")
	}
	state.Layers[2].plan = single
	single.placement = &canvasPlan{square: false, contours: placementBase}
	if state.objectRecovery(2) != nil {
		t.Fatal("crossed placement frames")
	}
}

func TestObjectReversalAndResize(t *testing.T) {
	raw := `{"strokes":[{"kind":"circle","points":[200,400,100],"fill":true,"color":"indigo"},{"kind":"rect","points":[550,400,750,600],"fill":true,"color":"red"}]}`
	original, ok := newObjectCatalog(raw, nil)
	if !ok {
		t.Fatal("fixture")
	}
	moved, _, change, ok := original.corrected(objectDelta{ID: 1, Shift: "up", Distance: 80}, nil)
	if !ok || !change.translateInk {
		t.Fatal("no motion for free shape")
	}
	fixed, _, change, ok := moved.corrected(objectDelta{UndoPrevious: true, ID: 2, Shift: "up", Distance: 80}, &objectRecovery{Before: original})
	if !ok || !change.translateInk || fixed.Objects[0] != original.Objects[0] || fixed.Objects[1].Y != 420 {
		t.Fatal("wrong-target correction did not preserve typed shape")
	}
	resized, raw, change, ok := fixed.corrected(objectDelta{ID: 1, ScalePercent: 50}, nil)
	if !ok || change.translateInk || resized.Objects[0].X != 200 || resized.Objects[0].Y != 400 || resized.Objects[0].Width != 100 || resized.Objects[0].Height != 100 || resized.Objects[1] != fixed.Objects[1] {
		t.Fatal("incorrect size or neighbor changed")
	}
	projectedObjects(t, nil, raw)
	if _, _, _, ok := fixed.corrected(objectDelta{ID: 1, ScalePercent: 300}, nil); ok {
		t.Fatal("out-of-bounds resize")
	}
	restored, _, _, ok := resized.corrected(objectDelta{UndoPrevious: true}, &objectRecovery{Before: fixed})
	if !ok || !slices.Equal(restored.Objects, fixed.Objects) {
		t.Fatal("failed to restore")
	}
	recolored, _, ok := original.apply(objectDelta{ID: 1, Color: "green"})
	if !ok {
		t.Fatal("first recolor")
	}
	selective, _, change, ok := recolored.corrected(objectDelta{UndoPrevious: true, ID: 2, Color: "green"}, &objectRecovery{Before: original})
	if !ok || change.translateInk || selective.Objects[0] != original.Objects[0] || selective.Objects[1].Color != "green" {
		t.Fatal("wrong-target recolor")
	}
}

func TestObjectRepairProposalBoundariesV2(t *testing.T) {
	grid := gridFromGeometry(placementBase)
	catalog, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	grid.occupied = map[string]gridMember{"2,1": {Color: "blue", Symbol: "☂"}}
	task := objectTask{catalog: catalog, plan: &canvasPlan{Request: "I meant to move the original one."}, recovery: &objectRecovery{Added: &inkObject{Symbol: "☂", Cell: "b2"}, retire: "private-extra"}}
	change := `{"id":4,"cell":"b2","undo_previous":true}`
	empty := []llm.Delta{{Text: "{}", Done: true}}
	correct := []llm.Delta{{Text: change, Done: true}}
	double := []llm.Delta{{ToolCalls: []llm.ToolCall{{Name: "edit_object", Arguments: change}, {Name: "edit_object", Arguments: `{"id":1,"delete":true}`}}, Done: true}}
	// Spatial overlap alone grants no withdrawal. A veto on a plain
	// move cannot broaden it into a destructive correction on retry.
	for _, raw := range []string{`{"id":4,"shift":"up","distance":1}`, `{"id":4,"cell":"b2"}`} {
		plain, issue := task.validatePatch([]byte(raw), grid)
		if issue != "" || plain.next == nil || !plain.change.translateInk || plain.change.retireInk != "" || plain.next.Objects[3].Cell != "b2" {
			t.Fatal("overlap changed withdrawal authority", raw, issue)
		}
		model := &scriptModel{objectVerdicts: []string{`{"authority":"unconditional","decision":"wrong_effect"}`}, script: [][]llm.Delta{{{Text: raw, Done: true}}, correct}}
		s := session{provider: &Provider{model: model}}
		patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, &inkStream{grid: grid})
		if err != nil || patch.next != nil || patch.change.retireInk != "" || len(model.objectChecks) != 1 || len(model.requests()) != 2 {
			t.Fatal("review widened withdrawal authority", err, patch.issue)
		}
	}
	for _, tc := range []struct {
		name          string
		first, second []llm.Delta
		want          bool
		calls         int
	}{
		{"explicit withdrawal", correct, empty, true, 1},
		{"ambiguous", empty, correct, false, 1},
		{"multiple", double, correct, true, 2},
		{"invalid id", []llm.Delta{{Text: `{"id":998,"delete":true}`, Done: true}}, correct, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := &scriptModel{script: [][]llm.Delta{tc.first, tc.second, correct}}
			s := &session{provider: &Provider{model: model}}
			sketch := &inkStream{grid: grid}
			patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, sketch)
			if err != nil || (patch.next != nil) != tc.want || sketch.attempted || sketch.repairAttempted != (tc.calls == 2) || len(model.requests()) != tc.calls {
				t.Fatalf("unexpected decision: %v, %d requests", err, len(model.requests()))
			}
			if tc.want && (patch.change.retireInk != "private-extra" || !patch.change.translateInk) {
				t.Fatal("accepted a partial correction")
			}
			for _, req := range model.requests() {
				data, _ := json.Marshal(req)
				if strings.Contains(string(data), "private-extra") || len(req.Tools) != 1 || req.Tools[0].Name != "edit_object" || len(req.Messages) != 2 {
					t.Fatal("expanded repair scope")
				}
			}
		})
	}
}

func TestObjectRecentEditEvidence(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	moved, _, _ := c.apply(objectDelta{ID: 4, Cell: "b2"})
	effect := drawingEffect{Layer: 2, Action: "translate", AfterCount: 4, Changes: []memberChange{{Before: &c.Objects[3], After: &moved.Objects[3]}}}
	recent := []drawingEffect{effect}
	if c.recentEdit(2, recent) || moved.recentEdit(1, recent) || !moved.recentEdit(2, recent) || moved.recentEdit(2, append(recent, drawingEffect{Action: "clear"})) {
		t.Fatal("accepted stale or missing motion evidence")
	}
	for _, tc := range []struct {
		raw           string
		allowed, want bool
	}{
		{`{"already_applied":4}`, true, true},
		{`{"already_applied":3}`, true, false},
		{`{"already_applied":4}`, false, false},
		{`{"already_applied":true}`, true, false},
		{`{"already_applied":true}`, false, false},
		{`{"already_applied":true,"id":4,"delete":true}`, true, false},
	} {
		s := &session{provider: &Provider{model: &scriptModel{script: [][]llm.Delta{{{Text: tc.raw, Done: true}}}}}}
		task := objectTask{catalog: moved, plan: &canvasPlan{layer: 2}, recent: recent, allowApplied: tc.allowed}
		patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, new(inkStream))
		if (err == errAlreadyApplied) != tc.want || patch.next != nil {
			t.Fatal("unverified result or additional action")
		}
	}
}

func TestObjectPartialRestoration(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	current, _, _ := c.apply(objectDelta{ID: 1, Color: "purple"})
	current, _, _ = current.apply(objectDelta{ID: 2, Color: "purple"})
	task := objectTask{catalog: current, plan: &canvasPlan{Request: "Restore only the first one."}, recovery: &objectRecovery{Before: c}}
	model := &scriptModel{script: [][]llm.Delta{{{Text: `{"id":1,"color":"red","undo_previous":true}`, Done: true}}, {{Text: `{"id":1,"color":"red"}`, Done: true}}}}
	s := &session{provider: &Provider{model: model}}
	patch, err := s.planObject(t.Context(), task.editRequest(0, nil), task, new(inkStream))
	if err != nil || patch.next == nil || patch.change.undoPrevious || patch.next.Objects[0] != c.Objects[0] || !slices.Equal(patch.next.Objects[1:], current.Objects[1:]) {
		t.Fatal("undid unrelated changes")
	}
}

func TestRestorePaintSubset(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	current := *c
	current.Objects = slices.Clone(c.Objects)
	for i := 0; i < 3; i++ {
		current.Objects[i].Color = "orange"
	}
	task := objectTask{catalog: &current, plan: &canvasPlan{Request: "Only keep the change on the middle one."}, recovery: &objectRecovery{Before: c}}
	props := task.editRequest(0, nil).Tools[0].Parameters["properties"].(map[string]any)
	if props["undo_previous"] != nil || props["restore_ids"] == nil {
		t.Fatal("unscoped palette undo")
	}
	patch, issue := task.validatePatch([]byte(`{"restore_ids":[3,1]}`), nil)
	if issue != "" || patch.next == nil || patch.next.Objects[0] != c.Objects[0] || patch.next.Objects[2] != c.Objects[2] || patch.next.Objects[1] != current.Objects[1] || patch.next.Objects[3] != current.Objects[3] || current.Objects[0].Color != "orange" {
		t.Fatal("invalid restoration")
	}
	for _, bad := range []string{`{"restore_ids":[]}`, `{"restore_ids":[4]}`, `{"restore_ids":[3,3]}`, `{"restore_ids":[1],"id":2}`, `{"undo_previous":true}`} {
		if got, _ := task.validatePatch([]byte(bad), nil); got.next != nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestMoveToAdditionBindsOneSourceAndOneDestination(t *testing.T) {
	c, _ := newObjectCatalog(iconLayout, gridFromGeometry(placementBase))
	recovery := &objectRecovery{Added: &inkObject{Cell: "b2", Symbol: "☂"}, retire: "private-extra"}
	task := objectTask{catalog: c, plan: &canvasPlan{Request: "The original should have moved there."}, recovery: recovery}
	const move = `{"move_to_addition_from":"b1"}`
	patch, issue := task.validatePatch([]byte(move), c.grid)
	if issue != "" || patch.next == nil || !patch.change.translateInk || patch.change.retireInk != recovery.retire || patch.next.Objects[3].Cell != "b2" || c.Objects[3].Cell != "b1" {
		t.Fatalf("wrong scoped correction: %+v %s", patch, issue)
	}
	for _, tc := range []struct {
		raw, request string
		recovery     *objectRecovery
	}{
		{move, "Move it to C1", recovery}, {move, "", nil}, {move, "", &objectRecovery{Added: recovery.Added}},
		{`{"move_to_addition_from":"b1","delete":true}`, "", recovery},
		{`{"move_to_addition_from":"b2"}`, "", recovery},
		{`{"move_to_addition_from":"c1"}`, "", recovery},
	} {
		if tc.request != "" {
			task.plan.Request = tc.request
			requireRejectedEdit(t, task, tc.raw)
			continue
		}
		if _, ok := c.decodeCorrection([]byte(tc.raw), tc.recovery); ok {
			t.Fatal("accepted unbound correction", tc)
		}
	}
}
