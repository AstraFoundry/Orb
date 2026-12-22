package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
)

func TestGridPaletteScope(t *testing.T) {
	for _, draft := range []gridLayout{
		{Rows: 5, Columns: 11, Lines: true, DotInset: 2, First: "purple", Alternate: "purple"},
		{Rows: 3, Columns: 6, First: "blue", Alternate: "blue"},
	} {
		raw, err := json.Marshal(draft)
		if err != nil {
			t.Fatal(err)
		}
		var complete gridLayout
		if json.Unmarshal(raw, &complete) == nil {
			t.Fatal("draft accepted as final layout")
		}
		c, err := decodeContext([]byte(`{"mode":"ink","drawing":{"edit":"add_separate","brush":"grid","grid":` + string(raw) + `}}`))
		if err != nil || c.Layout != nil || c.gridDraft == nil || *c.gridDraft != draft {
			t.Fatal("construction not isolated", c, err)
		}
		for _, args := range []string{
			`{"first":"white","alternate":"` + draft.First + `"}`,
			`{"first":"` + draft.First + `","alternate":"white"}`,
			`{"first":"white","alternate":"black"}`,
			`{"first":"unknown","alternate":"` + draft.First + `"}`,
			`{"first":"` + draft.First + `","alternate":"` + draft.First + `"}`,
			`{"first":"` + draft.First + `","alternate":null}`,
			`{"first":"` + draft.First + `","first":"` + draft.First + `","alternate":"white"}`,
			`{"first":"` + draft.First + `","alternate":"white","rows":6}`,
			`{"first":"` + draft.First + `","alternate":"white","op":"clear"}`,
		} {
			model := &scriptModel{script: [][]llm.Delta{{{Text: args, Done: true}}}}
			r := new(response)
			s := &session{active: r, provider: &Provider{model: model}}
			s.prepareCanvas(r, c, "synthetic grid request")
			next := new(response)
			s.active = next
			resumed := s.prepareCanvas(next, turnContext{Mode: "ink", Edit: "resume"}, "continue")
			if resumed.gridDraft == nil || *resumed.gridDraft != draft || resumed.Layout != nil {
				t.Fatal("changed pending construction")
			}
			out, err := s.planGrid(t.Context(), next.drawing)
			req := model.requests()
			if len(req) != 1 || len(req[0].Tools) != 1 || req[0].Tools[0].Name != "plan_grid_colors" || req[0].WindowPreview != nil || *c.gridDraft != draft {
				t.Fatal("expanded palette authority")
			}
			props := req[0].Tools[0].Parameters["properties"].(map[string]any)
			if len(props) != 2 || props["first"] == nil || props["alternate"] == nil {
				t.Fatal("wrong color schema")
			}
			want := draft
			switch args {
			case `{"first":"white","alternate":"` + draft.First + `"}`:
				want.First = "white"
			case `{"first":"` + draft.First + `","alternate":"white"}`:
				want.Alternate = "white"
			default:
				if err == nil || out != nil {
					t.Fatal("accepted unsafe palette", args)
				}
				continue
			}
			if err != nil || out == nil || *out != want || gridFromGeometry(out.geometry()) == nil {
				t.Fatal("changed grid", out, err)
			}
		}
	}
}

func TestGridPaletteRequiresUnambiguousSelection(t *testing.T) {
	const draft = `{"mode":"ink","drawing":{"brush":"grid","edit":"add_separate","grid":{"rows":3,"columns":4,"first":"orange","alternate":"orange"}}}`
	for _, change := range [][2]string{
		{`"ink"`, `"clear"`}, {`"mode":"ink",`, ""}, {`"brush":"grid"`, `"brush":"text"`},
		{`"edit"`, `"color":"green","edit"`}, {"add_separate", "replace_latest"},
		{`"rows":3`, `"rows":3,"rows":4`}, {`"rows":3`, `"rows":0`}, {`"rows":3`, `"dot_inset":1,"rows":3`},
		{`"first":"orange"`, `"first":"other"`}, {`"columns"`, `"op":"clear","columns"`},
		{`"drawing"`, `"brush":"grid","drawing"`},
	} {
		raw := strings.Replace(draft, change[0], change[1], 1)
		model := &scriptModel{script: [][]llm.Delta{{{Text: raw, Done: true}}}}
		s := &session{provider: &Provider{model: model}}
		if _, err := s.resolveContext(t.Context(), []llm.Message{{Role: "user", Content: "Change the pattern."}}); err == nil || len(model.requests()) != 1 {
			t.Fatal("reopened invalid selection", raw, err)
		}
	}
}
