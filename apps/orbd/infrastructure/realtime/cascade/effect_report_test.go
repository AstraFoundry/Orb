package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Hold the wording and intended destination constant. Only a matching
// receipt for an identity-preserving patch can support the movement claim.
func TestDrawingReportCounterfactual(t *testing.T) {
	const requested = "Move the umbrella to B2."
	const claim = "I moved the umbrella."
	call := func(name, args string) []llm.Delta {
		return []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{{Name: name, ID: "choice", Arguments: args}}}}
	}
	for _, action := range []string{"append", "translate", "unconfirmed"} {
		t.Run(action, func(t *testing.T) {
			selection := `{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"caption":"Untrusted prewritten success."}}`
			tool := call("edit_object", `{"id":4,"cell":"b2"}`)
			if action == "append" {
				selection = `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"symbol_count":1,"caption":"Untrusted prewritten success."}}`
				tool = call(realtime.AnnotateScreen, `{"strokes":[{"row":1,"symbols":" ☂ ","color":"blue"}]}`)
			}
			model := &scriptModel{script: [][]llm.Delta{call("select_context", selection), tool},
				reportScript: [][]llm.Delta{{{Text: claim, Done: true}}, {{Text: claim, Done: true}}}, rejectReport: action == "append"}
			p := NewCustom(model, new(fakeEar), fakeSpeech{})
			defer p.Close()
			ss, err := p.Open(t.Context(), realtime.Config{TextOnly: true, Language: "en", Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
			if err != nil {
				t.Fatal(err)
			}
			defer ss.Close()
			s := ss.(*session)
			s.mu.Lock()
			s.recordCanvas(&response{nextInk: "private-grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("private-grid", 0))
			s.recordCanvas(&response{nextInk: "private-icons", contours: iconLayout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed, Design: "weather"}}, readyAck("private-icons", 0))
			s.mu.Unlock()
			if err := ss.SendText(requested); err != nil {
				t.Fatal(err)
			}
			ev := waitEvent(t, ss, realtime.ToolCall)
			if len(model.reports) > 0 || ev.TranslateInk != (action != "append") {
				t.Fatal("premature report or wrong movement binding")
			}
			ack := readyFor(t, ev)
			if action == "unconfirmed" {
				ack = readyAck("expired", 0)
			}
			if err := ss.RespondTool(ev.CallID, ack); err != nil {
				t.Fatal(err)
			}
			line := waitEvent(t, ss, realtime.ResponseText).Text
			waitEvent(t, ss, realtime.ResponseDone)
			if (line == claim) != (action == "translate") || strings.Contains(line, "prewritten") || len(model.requests()) != 2 {
				t.Fatal("false claim or action replay", line)
			}
			state, _ := s.canvasFacts()
			if action == "unconfirmed" {
				if len(model.reports) != 0 || len(state.Recent) != 2 || !state.Uncertain {
					t.Fatal("unconfirmed motion published")
				}
				return
			}
			if len(state.Recent) != 3 || len(model.reports) != len(model.reportReviews) || len(model.reports) != map[string]int{"append": 2, "translate": 1}[action] {
				t.Fatal("wrong evidence or retry budget")
			}
			for _, req := range model.reports {
				var report effectReport
				data := req.Messages[1].Content
				if strings.Contains(data, requested) {
					t.Fatal("requested move leaked into a self-describing report")
				}
				if len(req.Tools) != 0 || strings.Contains(data, "private-") || strings.Contains(data, "prewritten") || strings.Contains(data, claim) || json.Unmarshal([]byte(data), &report) != nil || report.Request != "" {
					t.Fatal("leaked untrusted claim or capability", data)
				}
				e := report.Effect
				if action == "append" {
					if len(report.Retained) != 4 || len(report.Members) != 0 || e.AfterCount != 0 {
						t.Fatal("ambiguous cross-layer member scope", data)
					}
					for _, member := range report.Retained {
						if member.ID != 0 {
							t.Fatal("unrelated layer ordinal leaked")
						}
					}
				}
				if e.Action != action || len(e.Changes) != 1 || e.Changes[0].After == nil || e.Changes[0].After.Cell != "b2" || strings.Contains(data, `"row"`) || strings.Contains(data, `"row_from_bottom"`) || strings.Contains(data, `"layer"`) {
					t.Fatal("missing actual effect", data)
				}
				prev := e.Changes[0].Before
				if action == "translate" {
					if !e.Animated || prev == nil || prev.Cell != "b1" || prev.ID != e.Changes[0].After.ID || e.BeforeCount != 0 || e.AfterCount != 0 || state.Recent[2].BeforeCount != 4 || state.Recent[2].AfterCount != 4 || len(state.Layers) != 2 {
						t.Fatal("missing identity", data)
					}
				} else if e.Animated || prev != nil || state.Recent[len(state.Recent)-1].AfterCount != 1 || len(state.Layers) != 3 || state.Layers[1].plan.objects.Objects[3].Cell != "b1" {
					t.Fatal("addition reported as movement", data)
				}
			}
		})
	}
}

func TestEffectScopeAndRetention(t *testing.T) {
	s := &session{provider: new(Provider)}
	for i := 0; i < 9; i++ {
		key := string(rune('a' + i))
		s.recordCanvas(&response{nextInk: key, contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck(key, 0))
	}
	facts, _ := s.canvasFacts()
	if len(facts.Recent) != 6 || facts.Recent[0].Layer != 4 || facts.Recent[5].Rows != 2 || facts.Recent[5].Columns != 3 {
		t.Fatal("invalid command history", facts.Recent)
	}
	report, _ := json.Marshal(facts.Recent[5])
	if strings.Contains(string(report), "members_after") {
		t.Fatal("a grid has no member catalog")
	}
	s.recordCanvas(&response{}, `{"status":"cleared"}`)
	if state, _ := s.canvasFacts(); state != nil || len(facts.Recent) != 6 {
		t.Fatal("history survived clear or old snapshot mutated")
	}
}

func TestCorrectionHonorsMemberFrame(t *testing.T) {
	pop, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"brush":"grid","symbol_count":2}}`))
	if err != nil || pop.Edit != "add_detail" || pop.Brush != "pen" || pop.Layout != nil || pop.SymbolCount != 2 {
		t.Fatal(pop, err)
	}
	if _, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"brush":"grid","symbol_count":2,"grid":{"rows":3,"columns":3,"first":"white","alternate":"black"}}}`)); err == nil {
		t.Fatal("mixed symbol placement and new grid")
	}

	c, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"brush":"grid","connected":false}}`))
	if err != nil || c.Edit != "edit_object" || c.Layer != 2 || c.Brush != "" || c.Layout != nil {
		t.Fatal(c, err)
	}
	if _, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"brush":"grid","grid":{"rows":3,"columns":3,"first":"white","alternate":"black"}}}`)); err == nil {
		t.Fatal("accepted an unrelated construction")
	}
}

func TestAcknowledgedCorrectionIsNotReplayed(t *testing.T) {
	m := &scriptModel{script: [][]llm.Delta{
		{{Done: true, Text: `{"mode":"ink","correction":true,"drawing":{"edit":"edit_object","layer":2}}`}},
		{{Done: true, Text: `{"already_applied":4}`}},
	}, reportScript: [][]llm.Delta{{{Done: true, Text: "The original already moved."}}}}
	p := NewCustom(m, new(fakeEar), fakeSpeech{})
	defer p.Close()
	ss, err := p.Open(t.Context(), realtime.Config{Language: "en", TextOnly: true, Tools: []realtime.Tool{{Name: realtime.AnnotateScreen}}})
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	s := ss.(*session)
	s.mu.Lock()
	s.recordCanvas(&response{nextInk: "grid", contours: placementBase, drawing: &canvasPlan{square: true}}, readyAck("grid", 0))
	s.recordCanvas(&response{nextInk: "icons", contours: iconLayout, drawing: &canvasPlan{baseLayer: 1, placement: s.canvas.Committed, Design: "weather"}}, readyAck("icons", 0))
	base := s.canvas.Committed
	next, geometry, ok := base.objects.apply(objectDelta{ID: 4, Cell: "b2"})
	if !ok {
		s.mu.Unlock()
		t.Fatal("missing move")
	}
	plan := *base
	plan.objects, plan.Edit, plan.layer = next, "edit_object", 2
	s.recordCanvas(&response{drawing: &plan, previous: base, priorInk: "icons", nextInk: "confirmed", contours: geometry, objectChange: objectChange{translateInk: true}}, readyAck("confirmed", 0))
	s.mu.Unlock()
	if err := ss.SendText("I wanted that same umbrella to slide up there."); err != nil {
		t.Fatal(err)
	}
	if line := waitEvent(t, ss, realtime.ResponseText).Text; line != "The original already moved." {
		t.Fatal(line)
	}
	waitEvent(t, ss, realtime.ResponseDone)
	state, _ := s.canvasFacts()
	if len(m.requests()) != 2 || len(m.reports) != 1 || !strings.Contains(m.reports[0].Messages[1].Content, `"past_action_only":true`) || state.Pending != nil || state.mark != "confirmed" || len(state.Recent) != 3 {
		t.Fatal("replayed or lost the prior movement")
	}
	d := state.Recent[2].Changes[0]
	if d.Up != 1 || d.Down != 0 || d.Units != "cells" {
		t.Fatal(d)
	}
}

func TestMovementReportIsScopedToAffectedItems(t *testing.T) {
	a := inkObject{ID: 4, Symbol: "☂", Cell: "b1", Row: 2, Column: 2, Color: "blue"}
	b := a
	b.Row, b.Cell = 1, "b2"
	e := drawingEffect{Animated: true, Layer: 2, On: 1, Colors: []string{"red", "blue"}, BeforeColors: []string{"red", "blue"}, Changes: []memberChange{describeChange(&a, &b)}}
	raw, err := json.Marshal(e.spokenEffect())
	if err != nil || strings.Contains(string(raw), "red") || !strings.Contains(string(raw), `"up":1`) || !strings.Contains(string(raw), `"color":"blue"`) || strings.Contains(string(raw), `"row"`) {
		t.Fatal("incorrect movement facts", string(raw), err)
	}
	if e.Layer != 2 || e.Changes[0].Before.Row != 2 || len(e.Colors) != 2 {
		t.Fatal("speech mutated the confirmed change")
	}
}

func TestReportProjectsRelativeSize(t *testing.T) {
	before := &inkObject{ID: 2, Width: 432, Height: 250}
	after := &inkObject{ID: 2, Width: 216, Height: 125}
	e := drawingEffect{Action: "edit", Changes: []memberChange{describeChange(before, after)}}
	change := e.spokenEffect().Changes[0]
	if change.WidthRatio != 0.5 || change.HeightRatio != 0.5 || change.Before.Width != 0 || change.Before.Height != 0 || change.After.Width != 0 || change.After.Height != 0 || before.Width != 432 || after.Height != 125 {
		t.Fatal("size report leaked or mutated the member geometry", change)
	}
}

func TestReportRecolorOmitsUnchangedMembers(t *testing.T) {
	plan := func(color string) *canvasPlan {
		return &canvasPlan{Edit: "recolor", objects: &objectCatalog{Objects: []inkObject{{ID: 1, Color: color}, {ID: 2, Color: "blue"}, {ID: 3, Color: color}}}}
	}
	r := response{priorInk: "before", previous: plan("green")}
	next := plan("purple")
	e := r.confirmedEffect(canvasLayer{plan: next, Colors: []string{"purple", "blue"}})
	got := e.spokenEffect()
	if !got.selfDescribing(false) || got.Action != "recolor" || len(got.Changes) != 2 || got.Changes[0].Before.Color != "green" || got.Changes[1].After.Color != "purple" || got.Changes[1].After.ID != 3 || len(got.Colors) != 0 || len(reportMembers(next.objects, e)) != 0 {
		t.Fatal("unexpected projection", got)
	}
}

func TestTravelRetryOnlyForOneConfirmedMotion(t *testing.T) {
	a := inkObject{ID: 4, Symbol: "●", Cell: "d3", Color: "blue"}
	b := a
	b.Cell = "d5"
	e := drawingEffect{Action: "translate", Animated: true, Changes: []memberChange{describeChange(&a, &b)}}
	report := effectReport{Effect: e, Language: "en"}
	if travel, ok := report.travel(); !ok || travel != (cellTravel{"en", "d3", "d5"}) {
		t.Fatal(travel)
	}
	for _, bad := range []func(*effectReport){
		func(r *effectReport) { r.Past = true },
		func(r *effectReport) { r.Effect.Restored = true },
		func(r *effectReport) { r.Effect.Retired = &a },
		func(r *effectReport) { r.Effect.Animated = false },
		func(r *effectReport) { r.Effect.Changes = append(r.Effect.Changes, describeChange(&b, &a)) },
	} {
		copy := report
		bad(&copy)
		if _, ok := copy.travel(); ok {
			t.Fatal("reduced a compound or historical result")
		}
	}
}

func TestTravelNarrationKeepsVariantOutOfPaint(t *testing.T) {
	a := inkObject{ID: 1, Symbol: "★", Name: "BLACK STAR", Color: "blue", Cell: "a1"}
	b := a
	b.Cell = "a2"
	report := effectReport{Effect: drawingEffect{Action: "translate", Animated: true, Changes: []memberChange{describeChange(&a, &b)}}}
	bare := report.narration().Effect.Changes[0]
	if bare.Before.Name != "" || bare.After.Name != "" || bare.After.Symbol != "★" || bare.After.Color != "blue" || report.Effect.Changes[0].After.Name != "BLACK STAR" {
		t.Fatal("presentation and verifier must have distinct immutable projections")
	}
}

// Exercise the real publication boundary. A projection helper can pass
// unit tests even if a caller still marshals the planning record instead.
func TestTravelDraftAndReviewShareOneMember(t *testing.T) {
	a := inkObject{ID: 7, Symbol: "♦", Name: "BLACK DIAMOND SUIT", Color: "cyan", Cell: "e3"}
	b := a
	b.Cell = "d3"
	report := effectReport{Language: "en", Request: "misleading request",
		Effect:   drawingEffect{Action: "translate", Animated: true, BeforeCount: 3, AfterCount: 3, Changes: []memberChange{describeChange(&a, &b)}},
		Members:  []memberLocation{{Symbol: "⚓"}},
		Retained: []memberLocation{{Symbol: "♥"}},
	}
	const caption = "It moved from E3 to D3."
	model := &scriptModel{reportScript: [][]llm.Delta{{{Done: true, Text: caption}}}}
	s := session{provider: &Provider{model: model}}
	var shown, spoken string
	_, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt, report, func(_ realtime.EventKind, text string) { shown = text }, func(text string) error { spoken = text; return nil })
	if err != nil || shown != caption || spoken != caption || len(model.reports) != 1 || len(model.reportReviews) != 1 {
		t.Fatal("report was not verified and released once", err)
	}
	for _, req := range []llm.Request{model.reports[0], model.reportReviews[0]} {
		body := req.Messages[1].Content
		for _, bad := range []string{a.Name, "unicode_name", "members_before", "members_after", report.Request, "⚓", "♥"} {
			if strings.Contains(body, bad) {
				t.Errorf("unexpected %q in motion summary %s", bad, body)
			}
		}
		for _, fact := range []string{a.Symbol, a.Cell, b.Cell, `"paint":{"color":"cyan"}`} {
			if !strings.Contains(body, fact) {
				t.Errorf("missing %q in motion summary %s", fact, body)
			}
		}
	}
	if report.Effect.BeforeCount != 3 || report.Effect.Changes[0].Before.Name != a.Name || report.Members[0].Symbol != "⚓" {
		t.Fatal("altered original evidence")
	}
}

func TestRestoredMotionKeepsMeasuredReturnWithoutRegistryLabel(t *testing.T) {
	a := inkObject{ID: 2, Symbol: "♦", Name: "BLACK DIAMOND SUIT", Cell: "a4", Color: "purple"}
	b := a
	b.Cell = "c4"
	c := describeChange(&a, &b)
	c.Returned = true
	r := effectReport{Effect: drawingEffect{Action: "translate", Animated: true, Restored: true, Changes: []memberChange{c}}}
	v := r.narration().Effect
	if !v.Restored || !v.Changes[0].Returned || v.Changes[0].After.Name != "" || v.Changes[0].After.Color != "purple" || v.Changes[0].After.Cell != "c4" || r.Effect.Changes[0].After.Name != a.Name {
		t.Fatal("lost restoration or exposed registry label")
	}
	if _, ok := r.travel(); ok {
		t.Fatal("restoration reduced to a simple retry")
	}
	if correctionGuide([]drawingEffect{v}) != "" {
		t.Fatal("imagined duplicate correction")
	}
	v.Retired = &b
	if correctionGuide([]drawingEffect{v}) == "" || correctionGuide([]drawingEffect{v, r.Effect}) != "" {
		t.Fatal("duplicate guidance not scoped to latest compound correction")
	}
}

func TestDeclineLocaleAndCompoundEvidenceBoundaries(t *testing.T) {
	for _, tc := range []struct{ locale, language string }{{"en", "English"}, {"zh-Hans", "Simplified Chinese"}} {
		m := &scriptModel{script: [][]llm.Delta{{{Text: "No changes.", Done: true}}, {{Text: `{"decision":"release"}`, Done: true}}}}
		cfg := realtime.Config{Language: tc.locale}
		s := session{provider: &Provider{model: m}, cfg: cfg}
		noChange := func(realtime.EventKind, string) {}
		_, err := s.drawingDeclined(t.Context(), &response{}, llm.Message{Role: "user", Content: "Only if vacant."}, noChange, func(string) error { return nil })
		reqs := m.requests()
		if err != nil || len(reqs) != 2 {
			t.Fatal("missing gated draft", err)
		}
		for _, req := range reqs {
			if !strings.Contains(req.Messages[0].Content, tc.language) || strings.Contains(req.Messages[0].Content, correctionAccount) {
				t.Fatal("mis-scoped correction or wrong language", tc.locale)
			}
		}
	}
}

func TestReturnRetryKeepsReversalEvidence(t *testing.T) {
	a := inkObject{ID: 5, Cell: "d3", Symbol: "♠", Color: "purple"}
	b := a
	b.Cell = "b3"
	for _, tc := range []struct{ undo, returned bool }{{true, true}, {true, false}, {false, true}, {false, false}} {
		d := describeChange(&a, &b)
		d.Returned = tc.returned
		r := effectReport{Language: "en", Effect: drawingEffect{Action: "translate", Restored: tc.undo, Animated: true, Changes: []memberChange{d}}}
		retry, ok := r.returnMotion()
		if ok != (tc.undo || tc.returned) || ok && (retry.Reversed != tc.undo || retry.Returned != tc.returned || retry.From != "d3" || retry.To != "b3") {
			t.Fatalf("lost return %+v: %+v", tc, retry)
		}
		if _, ordinary := r.travel(); ordinary == ok {
			t.Fatal("ambiguous retry")
		}
		if ok {
			raw, err := json.Marshal(retry)
			if err != nil || !strings.Contains(string(raw), `"confirmed_origin":"d3"`) || strings.Contains(string(raw), "purple") {
				t.Fatalf("wrong evidence %s", raw)
			}
		}
		r.Effect.Retired = &a
		if _, ok := r.returnMotion(); ok {
			t.Fatal("reduced a compound correction")
		}
		r.Effect.Retired = nil
		r.Past = true
		if _, ok := r.returnMotion(); ok {
			t.Fatal("replayed a past action")
		}
	}
}
