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

// V2 separates typed validation from the model's veto. A verifier refusal
// must prevent dispatch. This script checks the protocol, not recognition.
func requireRejectedEdit(t *testing.T, task objectTask, raw string) {
	t.Helper()
	original := slices.Clone(task.catalog.Objects)
	if patch, issue := task.validatePatch([]byte(raw), task.catalog.grid); issue == "" {
		verdict := `{"authority":"unconditional","decision":"wrong_effect"}`
		if frame := task.recentFrame(); frame != nil && task.destination(task.preview(patch)) != nil && frame.ID != task.preview(patch).Changes[0].Before.ID {
			verdict = `{"authority":"unconditional","decision":"wrong_effect","reference":"independent"}`
		}
		m := &scriptModel{objectVerdicts: []string{verdict}}
		s := session{provider: &Provider{model: m}}
		if got := s.verifyObject(t.Context(), task, task.preview(patch)); got != wrongEffect || len(m.objectChecks) != 1 {
			t.Fatalf("semantic veto ignored for %s: %v", raw, got)
		}
		var evidence struct {
			Request string `json:"current_request"`
		}
		if json.Unmarshal([]byte(m.objectChecks[0].Messages[1].Content), &evidence) != nil || evidence.Request != task.plan.Request {
			t.Fatal("reviewer missing current instruction")
		}
	} else if patch.next != nil || patch.args != "" {
		t.Fatalf("dispatchable invalid edit %s", raw)
	}
	if !slices.Equal(original, task.catalog.Objects) {
		t.Fatal("proposal changed catalog")
	}
}

// A displaced target, negated address and protected neighbor all occur
// in the same request. They must not narrow the model's available tools.
func TestCollectionSchemaUsesStateAndForwardsWords(t *testing.T) {
	g := gridFromGeometry(strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":5,"columns":5`, 1))
	c, ok := newObjectCatalog(`{"strokes":[{"row":5,"color":"red","symbols":"★    "},{"row":2,"color":"red","symbols":"   ♥ "}]}`, g)
	if !ok {
		t.Fatal("catalog")
	}
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	snapshot := slices.Clone(c.Objects)
	base := task.editRequest(0, nil).Tools
	for _, text := range []string{"Move the star to C3.", "Make it C3 instead of B2.", "Leave B2 empty and put the star at C3.", "B2 was the old location. Move the star from A1 to C3.", "Keep D4 unchanged and put the star at C3."} {
		task.plan.Request = text
		req := task.editRequest(0, nil)
		if !reflect.DeepEqual(base, req.Tools) {
			t.Fatalf("word-dependent schema: %s", text)
		}
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"id":1,"cell":"C3"}`}}}, objectVerdicts: []string{`{"authority":"unconditional","decision":"accept"}`}}
		s := session{provider: &Provider{model: m}}
		patch, err := s.planObject(t.Context(), req, task, &inkStream{grid: g})
		if err != nil || patch.next == nil || patch.next.Objects[0].Cell != "c3" || patch.next.Objects[1] != snapshot[1] || len(m.objectChecks) != 1 {
			t.Fatalf("lost requested goal %q: %v %s", text, err, patch.issue)
		}
		for _, r := range []llm.Request{req, m.objectChecks[0]} {
			var seen struct {
				Request string `json:"current_request"`
			}
			if json.Unmarshal([]byte(r.Messages[1].Content), &seen) != nil || seen.Request != text {
				t.Fatal("cropped evidence")
			}
		}
	}
	if !slices.Equal(c.Objects, snapshot) {
		t.Fatal("proposal modified catalog")
	}
}

func TestCollectionAtomicTranslationV2(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, _ := newObjectCatalog(iconLayout, g)
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	before := slices.Clone(c.Objects)
	// The star enters the umbrella's previous position. Both IDs must
	// move at once, in either proposal order, including a direct swap.
	for _, test := range []struct{ raw, star, umbrella string }{
		{`{"ids":[3,4],"shift":"right","distance":1}`, "b1", "c1"},
		{`{"ids":[4,3],"shift":"right","distance":1}`, "b1", "c1"},
		{`{"edits":[{"id":3,"cell":"B1"},{"id":4,"cell":"A1"}]}`, "b1", "a1"},
	} {
		p, issue := task.validatePatch([]byte(test.raw), g)
		if issue != "" || p.next == nil || p.focus != 0 || !p.change.translateInk || !slices.Equal(p.next.Objects[:2], before[:2]) || p.next.Objects[2].Cell != test.star || p.next.Objects[3].Cell != test.umbrella {
			t.Fatalf("transaction %s: %+v %s", test.raw, p, issue)
		}
		for i, item := range p.next.Objects {
			if item.ID != before[i].ID || item.Symbol != before[i].Symbol || item.Color != before[i].Color {
				t.Fatal("lost identity")
			}
		}
		if len(task.preview(p).Changes) != 2 || len(projectedObjects(t, g, p.args)) != 8 || !slices.Equal(before, c.Objects) {
			t.Fatal("incorrect rendered count or mutated history")
		}
	}
	// Other layers supply observations. Sharing a coordinate leaves them unchanged.
	g = gridFromGeometry(placementBase)
	g.occupied = map[string]gridMember{"3,2": {Color: "teal", Symbol: "◇"}}
	if p, issue := task.validatePatch([]byte(`{"ids":[3,4],"shift":"right","distance":1}`), g); issue != "" || p.next == nil || p.next.Objects[3].Cell != "c1" || g.occupied["3,2"].Symbol != "◇" {
		t.Fatalf("cross-layer stacking failed: %v", issue)
	}
}

func TestCollectionAtomicFailureV2(t *testing.T) {
	g := gridFromGeometry(placementBase)
	c, _ := newObjectCatalog(iconLayout, g)
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	before := slices.Clone(c.Objects)
	for _, raw := range []string{
		`{"edits":[{"id":1,"color":"mint"},{"id":2,"cell":"A9"}]}`,
		`{"edits":[{"id":1,"color":"mint"},{"id":4,"cell":"A0"}]}`,
		`{"edits":[{"id":1,"color":"mint"},{"id":2,"color":"bogus"}]}`,
		`{"edits":[{"id":2,"color":"red"},{"id":2,"color":"mint"}]}`,
		`{"edits":[{"id":1,"color":"pink","id":2}]}`,
		`{"edits":[{"id":1,"color":"pink","color":null}]}`,
		`{"edits":[{"id":1,"color":"pink","undo_previous":true}]}`,
		`{"edits":[{"id":1,"color":"pink"}],"layer":1}`,
		`{"id":1,"ids":[1],"color":"purple"}`,
		`{"ids":[1,99],"color":"teal"}`,
		`{"ids":[1,1],"color":"orange"}`,
		`{"ids":[1,2],"color":"red"}`,
		`{"ids":[1,2,3,4],"delete":true}`,
		`{"ids":[1,2],"delete":true,"shift":"left","distance":1}`,
		`{"ids":[1,2],"color":"blue","retire_ink":"x"}`,
		`{"ids":[1,2],"color":"green","edits":[]}`,
		`{"ids":[],"color":"green"}`,
		`{"ids":[1,null],"color":"green"}`,
		`{"ids":[1,2],"delete":true,"color":"green"}`,
		`{"id":1,"source_cell":"C2","color":"green"}`,
		`{"id":2,"cell":"B2","cell":"C1"}`,
	} {
		if p, issue := task.validatePatch([]byte(raw), g); issue == "" || p.next != nil || p.args != "" || !slices.Equal(before, c.Objects) {
			t.Error("partial or invalid commit", raw)
		}
	}
	if p, issue := task.validatePatch([]byte(`{"edits":[{"id":1,"color":"mint"},{"id":4,"cell":"A1"}]}`), g); issue != "" || p.next == nil || p.next.Objects[0].Color != "mint" || p.next.Objects[2].Cell != "a1" || p.next.Objects[3].Cell != "a1" || !slices.Equal(before, c.Objects) {
		t.Fatal("failed to combine restyle and explicit overlay", issue)
	}
	task.plan.delegated = true
	if p, issue := task.validatePatch([]byte(`{"ids":[1,2],"color":"green"}`), g); issue == "" || p.next != nil {
		t.Fatal("delegated operation widened")
	}
}

func TestCollectionSubsetPaintAndContinuousFreeMotion(t *testing.T) {
	const raw = `{"strokes":[{"kind":"circle","points":[170,350,80],"fill":true,"color":"mint"},{"kind":"rect","points":[400,300,560,480],"fill":true,"color":"mint"},{"kind":"circle","points":[780,350,80],"fill":true,"color":"mint"}]}`
	c, ok := newObjectCatalog(raw, nil)
	if !ok {
		t.Fatal("free shapes")
	}
	original := slices.Clone(c.Objects)
	task := objectTask{catalog: c, plan: &canvasPlan{}}
	for _, tc := range []struct {
		patch  string
		colors []string
		offset int
		motion bool
	}{
		{`{"ids":[1,3],"color":"orange"}`, []string{"orange", "mint", "orange"}, 0, false},
		{`{"edits":[{"id":1,"color":"teal"},{"ids":[3],"color":"purple"}]}`, []string{"teal", "mint", "purple"}, 0, false},
		{`{"ids":[1,3],"shift":"up","distance":60}`, []string{"teal", "mint", "purple"}, -60, true},
		{`{"ids":[3,1],"shift":"down","distance":100}`, []string{"teal", "mint", "purple"}, 40, true},
	} {
		p, issue := task.validatePatch([]byte(tc.patch), nil)
		if issue != "" || p.next == nil || p.change.translateInk != tc.motion || len(task.preview(p).Changes) != 2 {
			t.Fatalf("proposal %s: %s", tc.patch, issue)
		}
		rendered := projectedObjects(t, nil, p.args)
		var colors []string
		for _, pt := range rendered {
			if pt.Color != "" {
				colors = append(colors, pt.Color)
			}
		}
		if !slices.Equal(colors, tc.colors) {
			t.Fatalf("paints %v, expected %v", colors, tc.colors)
		}
		if p.next.Objects[1] != original[1] || !slices.Equal(original, c.Objects) {
			t.Fatal("unselected shape changed")
		}
		for _, i := range []int{0, 2} {
			o := p.next.Objects[i]
			if o.ID != original[i].ID || o.X != original[i].X || o.Y != original[i].Y+tc.offset || o.Color != tc.colors[i] {
				t.Fatal("identity or position lost")
			}
		}
		task.catalog = p.next
	}
}

func TestCollectionReceiptBoundAcrossInterruption(t *testing.T) {
	tool := func(name, args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: name, ID: "proposal", Arguments: args}}}}
	}
	model := &scriptModel{script: [][]llm.Delta{
		tool("select_context", `{"mode":"ink","drawing":{"edit":"add_separate","color":"multicolor"}}`), tool(realtime.AnnotateScreen, placementBase),
		tool("select_context", `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"symbol_count":4}}`), tool(realtime.AnnotateScreen, iconLayout),
		tool("select_context", `{"mode":"member","subject":"Color the sky icons only"}`), tool("edit_object", `{"ids":[1,4],"color":"orange"}`),
		tool("select_context", `{"mode":"conversation"}`), {{Done: true, Text: "Four."}}, {{Done: true, Text: `{"decision":"release"}`}},
		tool("select_context", `{"mode":"member","subject":"Move the lower pair together"}`), tool("edit_object", `{"ids":[3,4],"shift":"right","distance":1}`),
		tool("select_context", `{"mode":"member","subject":"Revise the palette on this pair"}`), tool("edit_object", `{"edits":[{"id":3,"color":"green"},{"id":4,"color":"teal"}]}`),
	}}
	p := NewCustom(model, new(fakeEar), fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	var key string
	var prior *canvasPlan
	for i, text := range []string{"Draw a blank grid.", "Place the four icons.", "Make the sun and umbrella orange.", "What is two plus two?", "Shift the lower pair right one space.", "Actually, make that pair green and teal respectively."} {
		if err := ss.SendText(text); err != nil {
			t.Fatal(err)
		}
		if i == 3 {
			waitEvent(t, ss, realtime.ResponseDone)
			st, _ := ss.(*session).canvasFacts()
			if st.Committed != prior {
				t.Fatal("aside changed scene")
			}
			continue
		}
		ev := waitEvent(t, ss, realtime.ToolCall)
		var packet inkPacket
		if json.Unmarshal([]byte(ev.Arguments), &packet) != nil || packet.Ink.ID == "" || (i >= 2 && (ev.PriorInk != key || packet.Ink.Phase != "ready")) || ev.TranslateInk != (i == 4) {
			t.Fatalf("unexpected binding at %d", i)
		}
		key = packet.Ink.ID
		if i >= 2 {
			st, _ := ss.(*session).canvasFacts()
			if !st.Uncertain || st.Committed != prior {
				t.Fatal("published before receipt")
			}
		}
		if err := ss.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
			t.Fatal(err)
		}
		waitEvent(t, ss, realtime.ResponseDone)
		st, last := ss.(*session).canvasFacts()
		if last == nil || last.Status != "confirmed" || st.Uncertain {
			t.Fatalf("unverified turn %d", i)
		}
		prior = st.Committed
		if i >= 2 {
			if len(st.Layers) != 2 || len(prior.objects.Objects) != 4 || len(st.Recent[len(st.Recent)-1].Changes) != 2 {
				t.Fatal("lost collection changes")
			}
		}
	}
	for i, o := range prior.objects.Objects {
		if o.ID != i+1 || o.Color != []string{"orange", "red", "green", "teal"}[i] || o.Cell != []string{"a2", "c2", "b1", "c1"}[i] {
			t.Errorf("incorrect final state: %+v", o)
		}
	}
}
