package cascade

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestNamedPlacementMatchesStoredProjection(t *testing.T) {
	g := gridFromGeometry(placementBase)
	for _, spec := range []string{`"kind":"square","span_percent":35`, `"path":"M 50 70 L 600 110 L 290 300 Z"`} {
		named := `{"strokes":[{` + spec + `,"cells":["a1","C2","a1"],"color":"teal","fill":true}]}`
		old := strings.Replace(named, `"a1","C2","a1"`, `"1,2","3,1","1,2"`, 1)
		before, ok := g.contours(old, true, 0)
		after, valid := g.contours(named, true, 0)
		if !ok || !valid || !slices.Equal(before, after) {
			t.Fatalf("different paths %v vs %v", before, after)
		}
		prior, ok := newObjectCatalog(old, g)
		current, valid := newObjectCatalog(named, g)
		if !ok || !valid || !slices.Equal(prior.Objects, current.Objects) || current.Objects[1].Cell != "c2" {
			t.Fatal("different catalogs")
		}
		next, _, issue := current.applyDelta(objectDelta{ID: 2, Cell: "c1"})
		if issue != "" || next.Objects[1].Row != 2 || next.Objects[0] != current.Objects[0] {
			t.Fatal("wrong destination or sibling", issue)
		}
	}
}

func TestNamedPlacementRejectsMalformedAddress(t *testing.T) {
	g := gridFromGeometry(placementBase)
	for _, bad := range []string{"a01", " b1", "b1 ", "d1", "a3", "a0", "01,1", "+1,1", "1,1x", "1, 1", "2,3", "1,0", ""} {
		rec := `{"kind":"circle","span_percent":30,"cells":["` + bad + `"],"color":"mint","fill":true}`
		if _, ok := g.projectContour(json.RawMessage(rec)); ok {
			t.Errorf("accepted %q", bad)
		}
		if _, ok := newObjectCatalog(`{"strokes":[`+rec+`]}`, g); ok {
			t.Errorf("retained %q", bad)
		}
	}
}

func TestNamedPlacementReferencesAndStacks(t *testing.T) {
	g := gridFromGeometry(placementBase)
	g.occupied = map[string]gridMember{"3,1": {ID: 5, Color: "teal", Below: []gridMember{{ID: 4, Color: "red"}}}}
	stack := g.namedMembers()["c2"]
	if stack.ID != 5 || stack.Color != "teal" || len(stack.Below) != 1 || stack.Below[0].Color != "red" || g.occupied["3,1"].ID != 5 {
		t.Fatal("lost stack or changed source")
	}
	old := `{"strokes":[{"row":2,"symbols":" ♥ ","color":"teal"},{"cells":["3,1"],"path":"M 30 40 L 500 300","color":"orange","fill":false}]}`
	ref := string(g.placementReference(json.RawMessage(old)))
	if !strings.Contains(ref, `"row_from_bottom":1`) || !strings.Contains(ref, `"cells":["c2"]`) {
		t.Fatal(ref)
	}
	before, ok := g.contours(old, true, 0)
	after, valid := g.contours(g.placementGeometry(ref), true, 0)
	if !ok || !valid || !slices.Equal(before, after) {
		t.Fatal("reference changed geometry")
	}
	wide := tileGrid{columns: 32, rows: 32, lines: true}
	if col, row, valid := wide.address("AF32"); !valid || col != 32 || row != 1 {
		t.Fatal("lost multi-letter column")
	}
}
