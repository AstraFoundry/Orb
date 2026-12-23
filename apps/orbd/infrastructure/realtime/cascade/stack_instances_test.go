package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
)

// Preserve the exact duplicate records that V1 treated as invalid, in
// addition to the broader stable-identity and layout checks.
func TestStackInstances(t *testing.T) {
	t.Run("repeated shape address", func(t *testing.T) {
		g := gridFromGeometry(placementBase)
		const line = `{"cells":["1,1","1,1"],"path":"M 100 100 L 200 100 L 150 200 Z","fill":true,"color":"white"}`
		single, ok := g.projectContour(json.RawMessage(strings.Replace(line, `"1,1","1,1"`, `"1,1"`, 1)))
		double, both := g.projectContour(json.RawMessage(line))
		if !ok || !both || double != single+" | "+single {
			t.Fatal("geometry or depth was lost")
		}
	})
	t.Run("repeated glyph", func(t *testing.T) {
		g := gridFromGeometry(placementBase)
		g.symbolCount = 2
		const row = `{"row":1,"color":"red","symbols":"★  "}`
		stream := inkStream{display: turnContext{detail: true, square: true}.displayStyle(), grid: g, detail: true}
		raw := `{"strokes":[` + row + "," + row + "]}"
		if !stream.finishDisplay([]llm.ToolCall{geometryCall("one", raw)}) || stream.rejection != "" {
			t.Fatal("valid repeated placement rejected", stream.rejection)
		}
		obj, ok := newObjectCatalog(stream.contours, g)
		if !ok || len(obj.Objects) != 2 || obj.Objects[0].ID == obj.Objects[1].ID || obj.Objects[0].Cell != obj.Objects[1].Cell {
			t.Fatal("repeated placement lost a member")
		}
	})
}
