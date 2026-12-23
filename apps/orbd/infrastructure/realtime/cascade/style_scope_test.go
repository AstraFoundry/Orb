package cascade

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestStyleSelectionAndRecoveryScope(t *testing.T) {
	const draft = `{"edit":"recolor","layer":1,"palette_goal":"specified","keep_colors":["purple"]}`
	const valid = `{"mode":"ink","drawing":` + draft + `}`
	for _, raw := range []string{
		strings.Replace(valid, "specified", "invent", 1),
		strings.Replace(valid, "recolor", "add_detail", 1),
		strings.Replace(valid, `"specified"`, `"specified","palette_goal":"choose"`, 1),
		strings.Replace(valid, `"drawing"`, `"palette_goal":"specified","drawing"`, 1),
		`{"mode":"ink","drawing":{"edit":"edit_object","layer":1,"palette_goal":"contrast"}}`,
	} {
		if _, err := decodeContext([]byte(raw)); err == nil {
			t.Fatalf("accepted invalid scope %s", raw)
		}
	}
	// The conversation mode intentionally discards irrelevant provider defaults.
	if c, err := decodeContext([]byte(`{"mode":"conversation","palette_goal":"choose"}`)); err != nil || c.Mode != "conversation" || c.Goal != "" || c.Edit != "" {
		t.Fatalf("conversation acquired paint scope %+v %v", c, err)
	}
	for _, fresh := range []string{valid, strings.Replace(valid, "specified", "choose", 1), strings.Replace(valid, `"palette_goal":"specified",`, "", 1), strings.Replace(valid, "purple", "blue", 1)} {
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: fresh}}}}
		s := &session{provider: &Provider{model: m}}
		c, err := s.repairDrawingSelection(t.Context(), llm.Request{Messages: []llm.Message{{Role: "system"}}}, []byte(`{"drawing":`+draft+`}`), []string{"recolor"}, nil, errors.New("invalid selection"))
		if (err == nil) != (fresh == valid) || len(m.requests()) != 1 {
			t.Fatalf("scope repair %s: %v", fresh, err)
		}
		if err == nil && (c.Goal != "specified" || !slices.Equal(c.Kept, []string{"purple"})) {
			t.Fatal("lost edit scope")
		}
	}
}

func TestStyleReceiptPatternEvidence(t *testing.T) {
	base := &canvasPlan{contours: strings.Replace(placementBase, `"rows":2`, `"rows":3`, 1), Color: "multicolor", brush: "pen"}
	next, ok := base.restyle(map[string]string{"black": "green"})
	if !ok {
		t.Fatal("fixture")
	}
	next.Edit = "recolor"
	entry := canvasLayer{Number: 1, Rows: 3, Columns: 3, Colors: next.styleColors(), plan: next}
	r := &response{previous: base, priorInk: "retired"}
	e := r.confirmedEffect(entry).spokenEffect()
	if len(e.PaintBefore) != 1 || len(e.PaintAfter) != 1 || !slices.Equal(e.PaintBefore[0].Colors, []string{"white", "black"}) || !slices.Equal(e.PaintAfter[0].Colors, []string{"white", "green"}) || !slices.Equal(e.PaintAfter[0].Counts, []int{5, 4}) {
		t.Fatalf("missing pattern evidence %+v", e)
	}
	s := &session{canvas: canvasState{Committed: next, Layers: []canvasLayer{entry}, Recent: []drawingEffect{e}}}
	layers := s.renderedLayers()
	if len(layers) != 1 || len(layers[0].Paint) != 1 || !slices.Equal(layers[0].Paint[0].Colors, e.PaintAfter[0].Colors) {
		t.Fatal("missing passive evidence")
	}
	s.canvas.Uncertain = true
	if s.renderedLayers() != nil {
		t.Fatal("unverified paint exposed")
	}
}

func TestStyleNarrationGroupsOnlyActualChanges(t *testing.T) {
	changes := []memberChange{}
	for i, paint := range []string{"indigo", "red", "indigo"} {
		a := inkObject{ID: i + 8, Color: paint, Kind: "circle"}
		b := a
		b.Color = "green"
		changes = append(changes, describeChange(&a, &b))
	}
	report := effectReport{Request: "unverified", Effect: drawingEffect{Action: "recolor", Changes: changes}}
	n := report.narration()
	if !reflect.DeepEqual(n.Paint, []paintTransition{{From: "indigo", To: "green", Count: 2, Kinds: []string{"circle"}}, {From: "red", To: "green", Count: 1, Kinds: []string{"circle"}}}) || len(n.Effect.Changes) > 0 || n.Request != "" || report.Effect.Changes[0].Before.ID != 8 {
		t.Fatal("private member ordinals leaked or edits lost")
	}
	if summarizedPaint([]memberChange{{After: &inkObject{ID: 1, Color: "purple"}}}) != nil {
		t.Fatal("treated addition as paint")
	}
}

func TestStyleDetachedBackgroundAndColorConsolidation(t *testing.T) {
	p := &canvasPlan{brush: "pen", Color: "multicolor", placement: &canvasPlan{contours: placementBase}, contours: iconLayout}
	for _, detached := range []bool{true, false} {
		e := &canvasPlan{Edit: "recolor", detached: detached, paletteLimits: paletteLimits{Goal: "choose"}}
		req := p.styleRequest(e, nil)
		if strings.Contains(req.Messages[1].Content, "background_colors") == detached {
			t.Fatal("stale background")
		}
		if _, issue := p.evaluatePalette(e, p.styleColors(), map[string]string{"red": "blue", "blue": "red"}); issue != "" {
			t.Fatal("blocked contrast against background", issue)
		}
		merge := map[string]string{"red": "blue"}
		if _, issue := p.evaluatePalette(e, p.styleColors(), merge); issue != "" {
			t.Fatal("delegated consolidation rejected", issue)
		}
		e.Goal = "contrast"
		if _, issue := p.evaluatePalette(e, p.styleColors(), merge); issue == "" {
			t.Fatal("lost distinct groups")
		}
		e.Goal = "simplify"
		if _, issue := p.evaluatePalette(e, p.styleColors(), merge); issue != "" {
			t.Fatal(issue)
		}
	}
}

func TestStyleCaptionRewritesClippedLeadBeforeDelivery(t *testing.T) {
	const final = "The pattern is green and purple."
	m := &scriptModel{reportScript: [][]llm.Delta{{{Text: strings.Repeat("Long lead ", 22), Done: true}}, {{Text: final, Done: true}}}}
	s := &session{provider: &Provider{model: m}}
	var spoken, shown string
	report := effectReport{Language: "en", Effect: drawingEffect{Action: "recolor", Colors: []string{"green", "purple"}}}
	_, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt, report, func(_ realtime.EventKind, line string) { shown += line }, func(line string) error { spoken += line; return nil })
	if err != nil || len(m.reports) != 2 || len(m.reportReviews) != 1 || shown != final || spoken != final {
		t.Fatal(err, shown, spoken)
	}
}

func TestStylePassiveDraftCannotReleasePartialLead(t *testing.T) {
	model := &scriptModel{script: [][]llm.Delta{{{Text: strings.Repeat("information ", 28), Done: true}}}}
	s := session{provider: &Provider{model: model}}
	reply, err := s.streamResponse(t.Context(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "What changed?"}}}, func(realtime.EventKind, string) { t.Fatal("released clipped caption") }, func(string) error { t.Fatal("released clipped speech"); return nil }, true, &windowHistory{}, nil, deliveryGate{review: true, drawingLead: true})
	if err != nil || reply.Content != "" || len(reply.ToolCalls) > 0 || len(model.requests()) != 1 {
		t.Fatal("unexpected clipped draft", err)
	}
}

func TestStyleSummaryKeepsShapeSeparateFromColor(t *testing.T) {
	var changes []memberChange
	for i, glyph := range []string{"★", "✈", "★"} {
		a := inkObject{ID: i + 1, Symbol: glyph, Name: "private", Color: "cyan"}
		b := a
		b.Color = "purple"
		changes = append(changes, describeChange(&a, &b))
	}
	got := summarizedPaint(changes)
	if len(got) != 1 || got[0].Count != 3 || got[0].From != "cyan" || got[0].To != "purple" || !slices.Equal(got[0].Symbols, []string{"★", "✈"}) {
		t.Fatal(got)
	}
}

func TestStyleReadbackProjectsEveryCell(t *testing.T) {
	for _, g := range []gridLayout{
		{Rows: 2, Columns: 4, First: "pink", Alternate: "indigo"},
		{Rows: 3, Columns: 3, First: "blue", Alternate: "teal"},
		{Rows: 3, Columns: 4, First: "white", Alternate: "gray", Lines: true},
	} {
		p := &canvasPlan{contours: g.geometry(), layout: &g}
		s := &session{canvas: canvasState{Committed: p, Layers: []canvasLayer{{Number: 1, Rows: g.Rows, Columns: g.Columns, plan: p}}}}
		layers := s.renderedLayers()
		if len(layers) != 1 {
			t.Fatal("no layer")
		}
		cells := layers[0].Cells
		if g.Lines {
			if cells != nil {
				t.Fatal("invented cells on a line grid")
			}
			continue
		}
		if len(cells) != g.Rows {
			t.Fatal("missing row")
		}
		for row, values := range cells {
			if len(values) != g.Columns {
				t.Fatal("wrong row length")
			}
			for col, c := range values {
				want := g.First
				if row%2 != col%2 {
					want = g.Alternate
				}
				if c != want {
					t.Fatalf("wrong paint at %d,%d", row, col)
				}
			}
		}
	}
}

func TestStyleRejectedRewriteStillRequiresApproval(t *testing.T) {
	m := &scriptModel{rejectReport: true, reportScript: [][]llm.Delta{{{Text: "Invented details.", Done: true}}}, script: [][]llm.Delta{{{Text: "Red became green.", Done: true}}}}
	s := &session{provider: &Provider{model: m}}
	a := inkObject{ID: 2, Symbol: "★", Color: "red"}
	b := a
	b.Color = "green"
	report := effectReport{Language: "en", Effect: drawingEffect{Action: "recolor", Changes: []memberChange{describeChange(&a, &b)}}}
	_, err := s.drawingCaption(t.Context(), llm.Message{}, effectPrompt, report, func(realtime.EventKind, string) { t.Fatal("withheld caption released") }, func(string) error { t.Fatal("withheld speech released"); return nil })
	if !errors.Is(err, errUnsupportedReport) || len(m.reportReviews) != 2 || len(m.requests()) != 1 || len(m.requests()[0].Tools) != 0 {
		t.Fatal("wrong retry budget", err)
	}
	for _, req := range []llm.Request{m.requests()[0], m.reportReviews[1]} {
		data := req.Messages[1].Content
		if strings.Contains(data, "★") || strings.Contains(data, "Invented") || strings.Contains(data, "changed_item_count") || !strings.Contains(data, `"from":"red","to":"green"`) {
			t.Fatal("wrong evidence in retry", data)
		}
	}
}
