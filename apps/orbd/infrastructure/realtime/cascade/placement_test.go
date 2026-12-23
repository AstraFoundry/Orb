package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
	"orb.local/core/realtime"
)

const placementBase = `{"strokes":[{"color":"white","fill":true,"path":"M 200 100 L 800 100 L 900 900 L 100 900 Z","tiles":{"rows":2,"columns":3,"alternate":"black"}}]}`

func TestGridPlacements(t *testing.T) {
	g := gridFromGeometry(placementBase)
	if g == nil {
		t.Fatal("missing grid")
	}
	const row = `{"symbols":"★ ♥","row":2,"color":"red"}`
	const path = `{"cells":["1,1","2,1"],"path":"M 100 100 L 200 100 L 150 200 Z","fill":true,"color":"white"}`
	raw := `{"strokes":[` + row + "," + path + "]}"
	prefix, ok := g.contours(`{"strokes":[`+row+",", false, 0)
	full, complete := g.contours(raw, true, 0)
	if !ok || !complete || len(prefix) != 1 || len(full) != 2 || prefix[0] != full[0] {
		t.Fatal("preview diverged")
	}
	scene, _, err := (ink.Scene{}).Apply(ink.Update{ID: "symbols", Phase: "ready", Tool: "pen", Path: strings.Join(full, " | ")})
	if err != nil {
		t.Fatal(err)
	}
	pts := scene.Marks[0].Points
	if len(pts) != 16 || pts[0].Glyph != "★" || pts[2].Glyph != "♥" || pts[8].Color != "black" || pts[8].Fill {
		t.Fatal("lost symbol or same-color outline", pts)
	}
	for i, col := range []float64{0.5, 2.5} {
		x, y := g.at(col, 1.5)
		if pts[i*2].X+pts[i*2+1].X != 2*x || pts[i*2].Y+pts[i*2+1].Y != 2*y {
			t.Fatal("wrong center")
		}
	}
	for _, bad := range []string{
		`{"row":0,"symbols":"★ ♥","color":"red"}`,
		`{"row":3,"symbols":"★ ♥","color":"red"}`,
		`{"row":1,"symbols":"★","color":"red"}`,
		`{"row":1,"symbols":"   ","color":"red"}`,
		`{"row":1,"symbols":"abc","color":"red"}`,
		`{"row":1,"symbols":"★ ♥","color":"red","cells":["1,1"]}`,
		`{"row":1,"symbols":"★ ♥","color":"red","id":"private"}`,
		strings.Replace(path, "2,1", "0,1", 1), strings.Replace(path, "2,1", "4,1", 1), strings.Replace(path, "2,1", "2,1x", 1),
	} {
		if _, ok := g.projectContour(json.RawMessage(bad)); ok {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, ok := (*tileGrid)(nil).projectContour(json.RawMessage(row)); ok {
		t.Fatal("relative symbols without grid")
	}
}

func TestDetailScopeAndInterruption(t *testing.T) {
	s := new(session)
	add := func(key, geometry string, square bool) {
		r := &response{nextInk: key, contours: geometry, drawing: &canvasPlan{square: square}}
		s.recordCanvas(r, readyAck(r.nextInk, 0))
	}
	add("base", placementBase, true)
	add("other", `{"points":["1,2","3,4"]}`, false)
	prepare := func(c turnContext) (*response, turnContext) {
		r := new(response)
		s.active = r
		return r, s.prepareCanvas(r, c, "request")
	}
	c := turnContext{Mode: "ink", Edit: "add_detail", Layer: 1, Color: "blue"}
	prepare(c)
	r, choice := prepare(turnContext{Mode: "ink", Edit: "resume"})
	if !choice.detail || choice.grid == nil || r.inkBase != "base" || r.priorInk != "" || !choice.displayStyle().Square {
		t.Fatal("lost the original placement")
	}
	stream := &inkStream{display: choice.displayStyle(), detail: true, grid: choice.grid}
	calls := []llm.ToolCall{{ID: "call", Name: realtime.AnnotateScreen, Arguments: `{"strokes":[{"symbols":" ★ ","row":1,"color":"blue"}]}`}}
	if !stream.finishDisplay(calls) {
		t.Fatal("single-color addition rejected")
	}
	r.nextInk, r.contours = stream.display.ID, stream.contours
	rejected := response{nextInk: r.nextInk, drawing: r.drawing, contours: r.contours}
	s.recordCanvas(&rejected, `{"status":"ink_ready","error":"unconfirmed","finish":true}`)
	if len(s.canvas.Layers) != 2 {
		t.Fatal("ambiguous commit")
	}
	s.recordCanvas(r, readyAck(r.nextInk, 0))
	r2, rev := prepare(turnContext{Mode: "ink", Edit: "replace_layer", Layer: 3, Color: "multicolor"})
	if r2.inkBase != "" || r2.priorInk != r.nextInk || r2.base != r.base || rev.grid == nil || !rev.detail {
		t.Fatal("revision targeted the base")
	}
	s.canvas.Uncertain = true
	if r, got := prepare(c); got.Mode == "ink" || r.inkBase != "" {
		t.Fatal("revived an unconfirmed anchor")
	}
	prepare(turnContext{Mode: "ink", Edit: "add_separate"})
	add("new", placementBase, true)
	if len(s.canvas.Layers) != 1 || s.canvas.Layers[0].key != "new" {
		t.Fatal("revived historical layers")
	}
}

func TestRecolorChangesOnlyAuthoredSources(t *testing.T) {
	const dot = `{"strokes":[{"color":"red","fill":true,"path":"M 10 30 L 20 30 L 15 10 Z"}]}`
	p := canvasPlan{baseLayer: 1, contours: dot, Color: "red"}
	got, ok := p.restyle(map[string]string{"red": "green"})
	if !ok || p.contours != dot {
		t.Fatal("color change lost its source")
	}
	a, valid := contours(dot, true, 0)
	b, changed := contours(got.contours, true, 0)
	if !valid || !changed || len(b) != 1 || b[0] != strings.Replace(a[0], "red", "green", 1) {
		t.Fatal("path changed")
	}
	for _, raw := range []string{
		placementBase,
		`{"strokes":[{"color":"blue","path":"M 1 1 L 2 2","fill":false},{"color":"red","path":"M 2 2 L 3 3","fill":false}]}`,
		`{"strokes":[{"color":"red","symbols":"★","row":1}]}`,
	} {
		p.contours = raw
		if _, ok := p.restyle(map[string]string{"mint": "green"}); ok {
			t.Fatal("recolored a missing source in a structured layer")
		}
	}
}

func TestBottomAddressProjection(t *testing.T) {
	g := gridFromGeometry(placementBase)
	g.symbolCount = 4
	const raw = `{"strokes":[{"row_from_bottom":1,"color":"orange","symbols":"☀ ☂"},{"row_from_bottom":2,"color":"blue","symbols":"♥ ★"}]}`
	canonical := g.placementGeometry(raw)
	c, ok := newObjectCatalog(canonical, g)
	if !ok || c.Objects[0].Cell != "a1" || c.Objects[3].Cell != "c2" || g.placementGeometry(canonical) != canonical {
		t.Fatal(canonical, c)
	}
	preview, ok := g.contours(raw, false, 0)
	final, done := g.contours(canonical, true, 0)
	if !ok || !done || len(preview) != 1 || preview[0] != final[0] {
		t.Fatal(preview, final)
	}
	for _, bad := range []string{`"row":2`, `"row_from_bottom":3`, `"row_from_bottom":1,"row":2`, `"row_from_bottom":1,"row_from_bottom":2`} {
		wire := strings.Replace(raw, `"row_from_bottom":1`, bad, 1)
		if _, ok := g.contours(g.placementGeometry(wire), true, 0); ok {
			t.Fatal(wire)
		}
	}
	g.symbolCount = 1
	single := g.placementGeometry(`{"strokes":[{"row_from_bottom":1,"column":2,"color":"orange","symbol":"☀"}]}`)
	if c, ok := newObjectCatalog(single, g); !ok || c.Objects[0].Cell != "b1" {
		t.Fatal(single)
	}
}

func TestNoMixedFramePreviewAfterCommittedPrefix(t *testing.T) {
	g := gridFromGeometry(placementBase)
	g.symbolCount = 4
	prefix := `{"strokes":[{"row_from_bottom":1,"color":"blue","symbols":"★  "},`
	if _, ok := g.contours(prefix, false, 0); !ok {
		t.Fatal("no first row")
	}
	for _, suffix := range []string{`{"row":2,"color":"orange","symbols":"☀  "},`, `{"row_from_bottom":3,"color":"orange","symbols":"☀  "},`} {
		if _, ok := g.contours(prefix+suffix, false, 1); ok {
			t.Fatal("unsafe preview", suffix)
		}
	}
	invalid := g.placementGeometry(prefix + `{"row_from_bottom":3,"color":"orange","symbols":"☀  "}]}`)
	var batch contourBatch
	if json.Unmarshal([]byte(invalid), &batch) != nil || len(batch.Strokes) != 2 {
		t.Fatal(invalid)
	}
	if _, ok := g.projectContour(batch.Strokes[0]); !ok {
		t.Fatal("valid sibling lost")
	}
	if _, ok := g.projectContour(batch.Strokes[1]); ok || !(&inkStream{grid: g}).contourEnvelope(batch.Strokes[1]) {
		t.Fatal("range error lost", invalid)
	}
}

func TestEncodedDrawingUsesSameStrictSchema(t *testing.T) {
	const drawing = `{"edit":"add_separate","grid":{"rows":3,"columns":5,"first":"gray","alternate":"mint"}}`
	encode := func(value string) []byte {
		raw, _ := json.Marshal(map[string]string{"mode": "ink", "drawing": value})
		return raw
	}
	c, err := decodeContext(encode(drawing))
	if err != nil || c.Layout == nil || c.Layout.Rows != 3 || c.Layout.Columns != 5 {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"prefix " + drawing, drawing + "{}", strings.Replace(drawing, `"edit":`, `"edit":"resume","edit":`, 1), strings.Replace(drawing, `"rows":3`, `"rows":3,"rows":1`, 1), `{"mode":"control"}`, `{"edit":"add_separate","activate_app":"App"}`} {
		if _, err := decodeContext(encode(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}
