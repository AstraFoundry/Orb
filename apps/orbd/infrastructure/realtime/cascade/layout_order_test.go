package cascade

import (
	"encoding/json"
	"orb.local/core/llm"
	"reflect"
	"strings"
	"testing"
)

func TestLayoutOrderFromMeasuredCentersAndTiedEdges(t *testing.T) {
	m := []memberLocation{{Bounds: &freeBounds{10, 55, 24, 65}}, {Bounds: &freeBounds{24, 55, 47, 59}}, {Bounds: &freeBounds{13, 15, 21, 35}}}
	got := compareLayout(m)
	if got == nil || !reflect.DeepEqual(got.Horizontal, [][]int{{1, 3}, {2}}) || !reflect.DeepEqual(got.Vertical, [][]int{{3}, {2}, {1}}) || !reflect.DeepEqual(got.Top, [][]int{{3}, {1, 2}}) {
		t.Fatal(got)
	}
	m[0].Bounds = nil
	if compareLayout(m) != nil {
		t.Fatal("missing geometry became an origin")
	}
	m = []memberLocation{{Cell: "ab4"}, {Cell: "a2"}, {Cell: "a2"}, {Cell: "a3"}}
	got = compareLayout(m)
	if got == nil || !reflect.DeepEqual(got.Horizontal, [][]int{{2, 3, 4}, {1}}) || !reflect.DeepEqual(got.Vertical, [][]int{{1}, {4}, {2, 3}}) || !reflect.DeepEqual(got.Stacks, [][]int{{2, 3}}) {
		t.Fatal(got)
	}
	m[1] = memberLocation{Bounds: &freeBounds{13, 15, 21, 35}}
	if compareLayout(m) != nil {
		t.Fatal("different frames compared")
	}
}

func TestMeasuredLayoutHistoryUsesConfirmedLayerOnly(t *testing.T) {
	old := &objectCatalog{Objects: []inkObject{{ID: 7, X: 43, Y: 32, Width: 17, Height: 20}, {ID: 2, X: 65, Y: 24, Width: 15, Height: 18}}}
	newer := &objectCatalog{Objects: []inkObject{old.Objects[0], old.Objects[1]}}
	newer.Objects[1].Y = 80
	p := &canvasPlan{objects: newer, priorObjects: old}
	s := session{provider: new(Provider), canvas: canvasState{Committed: p, Layers: []canvasLayer{{plan: p}}}}
	layers := s.renderedLayers()
	if len(layers) != 1 || layers[0].Order == nil || layers[0].Before == nil || layers[0].Order.Vertical[0][0] != 1 || layers[0].Before.Vertical[0][0] != 2 {
		t.Fatal(layers)
	}
	newer.Objects[1].ID = 5
	if previousLayout(p) != nil {
		t.Fatal("identity changed")
	}
	s.canvas.Uncertain = true
	if len(s.renderedLayers()) != 0 {
		t.Fatal("unknown submission attributed")
	}
}

func TestMotionAndReviewProjection(t *testing.T) {
	for _, p := range []struct {
		from, to string
		want     cellOffset
	}{
		{"z4", "aa2", cellOffset{Right: 1, Below: 2}}, {"f9", "b14", cellOffset{Above: 5, Left: 4}},
	} {
		m := relativeCells(p.from, p.to)
		if m == nil || *m != p.want || relativeCells(p.from, p.from) != nil {
			t.Fatal(m)
		}
	}
	for _, tc := range []struct {
		raw     string
		want    draftFeedback
		invalid bool
	}{
		{`{"decision":"withhold","issue":"spatial_relation"}`, "spatial_relation", false},
		{`{"decision":"withhold","issue":"arbitrary review text"}`, "", true},
		{`{"decision":"release","issue":"relevance"}`, "", true},
	} {
		model := &scriptModel{script: [][]llm.Delta{{{Text: tc.raw, Done: true}}}}
		s := &session{provider: &Provider{model: model}}
		var hint draftFeedback
		ok, err := s.reviewWithFeedback(t.Context(), "A question", "A draft", "", &hint)
		if ok || hint != tc.want || (err != nil) != tc.invalid {
			t.Fatal(ok, hint, err)
		}
		b, _ := json.Marshal(model.requests()[0].Tools)
		if strings.Contains(string(b), "arbitrary review text") {
			t.Fatal("untrusted content entered the contract")
		}
	}
}

func TestDistinctPathsInsideOneAddressKeepTheirOwnAxes(t *testing.T) {
	g := gridFromGeometry(shelfGeometry)
	c, ok := newObjectCatalog(`{"strokes":[{"path":"M 260 340 L 300 290 L 301 360 Z","fill":true,"color":"purple"},{"path":"M 133 380 L 224 269 L 226 397 Z","fill":true,"color":"green"}]}`, g)
	if !ok {
		t.Fatal("invalid path fixture")
	}
	m := describeMembers(c)
	o := compareLayout(m)
	if len(m) != 2 || m[0].Cell == "" || m[0].Cell != m[1].Cell || m[0].Bounds == nil || m[1].Bounds == nil || o == nil || !reflect.DeepEqual(o.Horizontal, [][]int{{2}, {1}}) || !reflect.DeepEqual(o.Stacks, [][]int{{1, 2}}) {
		t.Fatal(m, o)
	}
}

func TestAbsoluteShiftKeepsDesignUnitsAcrossMembershipChanges(t *testing.T) {
	g := gridFromGeometry(shelfGeometry)
	raw := `{"strokes":[{"path":"M 58 256 L 402 256 L 402 320 L 58 320 Z","fill":true,"color":"blue"},{"path":"M 649 520 L 711 520 L 711 580 L 649 580 Z","fill":true,"color":"orange"}]}`
	c, ok := newObjectCatalog(raw, g)
	if !ok || c.Objects[0].Cell != "" {
		t.Fatal("invalid fixture")
	}
	original := c.Objects[0]
	adjusted := original
	if reason := c.revise(&adjusted, objectDelta{ID: 1, ScalePercent: 50, Shift: "right", Distance: 1}); reason != "" || adjusted.Cell == "" || adjusted.X != original.X+1 {
		t.Fatalf("resized shift %+v %q", adjusted, reason)
	}
	if reason := c.revise(&adjusted, objectDelta{ID: 1, ToID: 2, Relation: "left", Gap: 3}); reason != "" || adjusted.freeBounds().Right+3 != c.Objects[1].freeBounds().Left {
		t.Fatal("incompatible free frames", reason, adjusted)
	}
}
