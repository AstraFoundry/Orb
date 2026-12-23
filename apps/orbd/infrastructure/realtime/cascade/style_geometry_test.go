package cascade

import (
	"encoding/json"
	"slices"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

// Grade the applied path rather than the proposed palette or description.
// The expected result changes only the paint on original stroke boundaries.
func verifyStyleProjection(t *testing.T, source *canvasPlan, grid *tileGrid, changes map[string]string) *canvasPlan {
	t.Helper()
	raw := source.contours
	want := projectedObjects(t, grid, raw)
	for i, pt := range want {
		if color, ok := changes[pt.Color]; ok {
			want[i].Color = color
		}
	}
	next, ok := source.restyle(changes)
	if !ok || source.contours != raw || next.square != source.square || next.width != source.width || next.brush != source.brush || next.placement != source.placement {
		t.Fatal("lost source geometry or changed frame")
	}
	stream := inkStream{display: &ink.Update{ID: "style", Tool: "pen", Width: next.width, Square: next.square, Phase: "ready"}, detail: true, grid: grid}
	calls := []llm.ToolCall{geometryCall("style", next.contours)}
	if !stream.finishDisplay(calls) {
		t.Fatal("style rejected", stream.rejection)
	}
	var cmd inkPacket
	if err := json.Unmarshal([]byte(calls[0].Arguments), &cmd); err != nil {
		t.Fatal(err)
	}
	scene, _, err := (ink.Scene{}).Apply(cmd.Ink)
	if err != nil || len(scene.Marks) != 1 || !slices.Equal(scene.Marks[0].Points, want) {
		t.Fatal("style edit changed coordinates, stroke order, glyphs, fills, or unrelated colors", err)
	}
	return next
}

func TestStyleGeometryPattern(t *testing.T) {
	for _, initial := range []gridLayout{
		{Rows: 8, Columns: 8, First: "black", Alternate: "white"},
		{Rows: 5, Columns: 11, First: "black", Alternate: "white", Lines: true, DotInset: 2},
	} {
		layout := initial
		p := &canvasPlan{brush: "grid", Color: "multicolor", layout: &layout, square: true, width: 3, contours: layout.geometry()}
		if !slices.Equal(p.styleColors(), []string{"black", "white"}) {
			t.Fatal("lost ordered paint")
		}
		swapped := verifyStyleProjection(t, p, nil, map[string]string{"black": "white", "white": "black"})
		if layout != initial || swapped.layout == &layout || swapped.layout.First != "white" || swapped.layout.Alternate != "black" {
			t.Fatal("swap cascaded or mutated the confirmed layout")
		}
		next := verifyStyleProjection(t, swapped, nil, map[string]string{"black": "brown"})
		original, edited := gridFromGeometry(p.contours), gridFromGeometry(next.contours)
		if edited == nil || edited.corners != original.corners || edited.rows != original.rows || edited.columns != original.columns || edited.lines != original.lines || edited.colors != [2]string{"white", "brown"} {
			t.Fatal("grid frame changed")
		}
		for _, invalid := range []map[string]string{
			nil, {}, {"brown": "brown"}, {"purple": "black"}, {"white": "brown"}, {"brown": "invisible"}, {"white": "mint", "blue": "red"},
		} {
			if _, ok := next.restyle(invalid); ok {
				t.Errorf("accepted invalid changes %v", invalid)
			}
		}
	}
}

func TestStyleGeometryMixedContour(t *testing.T) {
	const raw = `{"strokes":[
		{"color":"red","fill":true,"path":"M100 200 L500 200 L500 800 L100 800 Z","bands":["orange","purple","orange"],"horizontal":true},
		{"color":"orange","fill":false,"path":"M 10 20 Q 30 40 50 60 M 10 80 L 120 90"},
		{"color":"cyan","fill":true,"kind":"circle","points":[790,440,100]},
		{"color":"mint","fill":true,"path":"M 55 28 L 200 82 L 190 248 L 10 210 Z","tiles":{"rows":2,"columns":4,"alternate":"purple"}}
	]}`
	p := &canvasPlan{brush: "pen", Color: "multicolor", square: true, contours: raw}
	if !slices.Equal(p.styleColors(), []string{"orange", "purple", "cyan", "mint"}) {
		t.Fatal("a hidden band placeholder displaced editable paint", p.styleColors())
	}
	if _, ok := p.restyle(map[string]string{"red": "teal"}); ok {
		t.Fatal("changed only an invisible field")
	}
	next := verifyStyleProjection(t, p, nil, map[string]string{"orange": "purple", "purple": "green"})
	verifyStyleProjection(t, next, nil, map[string]string{"mint": "gray"})
	if _, ok := next.restyle(map[string]string{"mint": "green"}); ok {
		t.Fatal("erased a pattern embedded in an illustration")
	}
}

func TestStyleGeometryMembers(t *testing.T) {
	g := gridFromGeometry(placementBase)
	for _, raw := range []string{
		iconLayout,
		`{"strokes":[{"kind":"square","fill":true,"span_percent":57,"color":"red","cells":["1,1","2,2"]},{"color":"blue","fill":false,"kind":"line","points":[50,400,950,400],"cells":["3,2"]}]}`,
	} {
		p := &canvasPlan{brush: "pen", Color: "multicolor", square: true, contours: raw, placement: &canvasPlan{contours: placementBase, square: true}, baseLayer: 1}
		p.objects = p.catalog()
		if p.objects == nil {
			t.Fatal("missing test catalog")
		}
		p.focusID = 73
		p.objects.Objects[0].ID = p.focusID
		saved := slices.Clone(p.objects.Objects)
		next := verifyStyleProjection(t, p, g, map[string]string{"red": "purple", "blue": "purple"})
		if next.Color != "purple" || next.focusID != 73 || !slices.Equal(saved, p.objects.Objects) {
			t.Fatal("source mutated or target lost")
		}
		for i := range saved {
			saved[i].Color = "purple"
		}
		if !slices.Equal(saved, next.objects.Objects) {
			t.Fatal("identity, shape or cell changed")
		}
		if _, _, ok := next.objects.apply(objectDelta{ID: 73, Color: "green"}); !ok {
			t.Fatal("subsequent local edit rejected")
		}
	}
}

func TestStyleGeometryInferredLattice(t *testing.T) {
	records := latticeRecords([]int{100, 300, 500}, []int{100, 300, 500, 700})
	records = append([]json.RawMessage{json.RawMessage(`{"kind":"rect","points":[90,90,510,710],"fill":true,"color":"white"}`)}, records...)
	raw, err := json.Marshal(contourBatch{Strokes: records})
	if err != nil {
		t.Fatal(err)
	}
	p := &canvasPlan{brush: "shape", square: true, Color: "multicolor", contours: string(raw)}
	p.objects = p.catalog()
	if _, ok := p.restyle(map[string]string{"blue": "white"}); ok {
		t.Fatal("erased existing line frame")
	}
	next := verifyStyleProjection(t, p, nil, map[string]string{"blue": "brown"})
	if next.objects == nil || next.objects.Objects[1].primitivePointsJSON == "" || gridFromGeometry(next.contours) == nil {
		t.Fatal("lost typed frame")
	}
}

func TestStyleGeometryUniform(t *testing.T) {
	for _, p := range []*canvasPlan{
		{brush: "text", Color: "red", label: `{"x":320,"y":40,"text":"red 100,100"}`, contours: `{"points":["320,40"]}`},
		{brush: "marker", Color: "red", width: 12, contours: `{"points":["100,100","120,800","|","400,100","410,800"]}`},
	} {
		p.objects = p.catalog()
		next, ok := p.restyle(map[string]string{"red": "teal"})
		if !ok || next.Color != "teal" || next.width != p.width || next.brush != p.brush || next.contours != p.contours || next.label != p.label {
			t.Fatal("edited literal content or geometry")
		}
		if p.objects != nil && (next.objects.Objects[0].Color != "teal" || p.objects.Objects[0].Color != "red") {
			t.Fatal("wrong disconnected pen color")
		}
	}
}
