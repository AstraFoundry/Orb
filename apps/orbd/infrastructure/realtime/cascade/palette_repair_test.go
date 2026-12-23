package cascade

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"orb.local/core/ink"
	"orb.local/core/llm"
)

func TestPaletteReplanning(t *testing.T) {
	const changed = `{"changes":[{"from":"red","to":"purple"},{"from":"blue","to":"orange"}]}`
	const swap = `{"changes":[{"from":"red","to":"blue"},{"from":"blue","to":"red"}]}`
	const empty = `{"changes":[]}`
	for _, tc := range []struct {
		name, goal, first, second, issue string
		calls                            int
	}{
		{"empty", "contrast", empty, changed, "", 2},
		{"unchanged", "choose", `{"changes":[{"from":"blue","to":"blue"}]}`, changed, "", 2},
		{"missing source", "contrast", `{"changes":[{"from":"cyan","to":"red"}]}`, changed, "", 2},
		{"collapse", "contrast", `{"changes":[{"from":"blue","to":"red"}]}`, changed, "", 2},
		{"permutation", "contrast", swap, changed, "", 1},
		{"requested swap", "specified", swap, changed, "", 1},
		{"invalid destination", "choose", `{"changes":[{"from":"red","to":"unknown"}]}`, changed, "", 2},
		{"legacy empty", "", empty, changed, "empty_proposal", 1},
		{"decline", "choose", `{"changes":[],"decline":"unresolved"}`, changed, "declined", 1},
		{"decline during repair", "contrast", empty, `{"changes":[],"decline":"conflict"}`, "declined", 2},
		{"veto", "choose", `{"changes":[{"from":"blue","to":"red"}],"decline":"unsupported"}`, changed, "invalid_proposal", 1},
		{"mixed", "contrast", `{"changes":[],"op":"clear"}`, changed, "invalid_proposal", 1},
		{"repair exhausted", "contrast", empty, `{"changes":[{"from":"red","to":"blue"}]}`, "constraint_conflict", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: tc.first}}, {{Done: true, Text: tc.second}}}}
			s := &session{provider: &Provider{model: m}}
			p := &canvasPlan{brush: "pen", Color: "multicolor", square: true, contours: iconLayout, placement: &canvasPlan{contours: placementBase, square: true}, baseLayer: 1}
			p.objects = p.catalog()
			before := slices.Clone(p.objects.Objects)
			sk := &inkStream{display: &ink.Update{ID: "style", Tool: "pen", Width: 3, Square: true, Phase: "ready"}, detail: true, grid: gridFromGeometry(placementBase)}
			r := &response{previous: p, priorInk: "prior", drawing: &canvasPlan{Edit: "recolor", paletteLimits: paletteLimits{Goal: tc.goal}}}
			reply, reason := s.patchStyle(t.Context(), r, sk, nil)
			reqs := m.requests()
			if len(reqs) != tc.calls || sk.repairAttempted != (tc.calls == 2) || r.styleIssue != tc.issue || sk.attempted || !slices.Equal(before, p.objects.Objects) {
				t.Fatalf("calls=%d, repair=%t, issue=%q, reason=%q", len(reqs), sk.repairAttempted, r.styleIssue, reason)
			}
			if tc.issue != "" {
				if reason == "" || sk.restyled != nil || len(reply.ToolCalls) != 0 {
					t.Fatal("unsafe replacement")
				}
				return
			}
			if reason != "" || sk.restyled == nil || len(reply.ToolCalls) != 1 {
				t.Fatal("no replacement", reason)
			}
			var data struct {
				Destinations []string `json:"available_destinations"`
			}
			if json.Unmarshal([]byte(reqs[0].Messages[1].Content), &data) != nil || !slices.Equal(data.Destinations, ink.Colors()) {
				t.Fatal("palette hidden")
			}
			expected := map[string]string{"red": "purple", "blue": "orange"}
			if tc.calls == 1 {
				expected = map[string]string{"red": "blue", "blue": "red"}
			}
			for i := range before {
				before[i].Color = expected[before[i].Color]
			}
			if !slices.Equal(before, sk.restyled.objects.Objects) {
				t.Fatal("wrong paint or identity")
			}
		})
	}
}

func TestPalettePlacedGlyphGroups(t *testing.T) {
	base := strings.Replace(placementBase, `"rows":2,"columns":3`, `"rows":8,"columns":8`, 1)
	p := &canvasPlan{brush: "pen", Color: "multicolor", square: true, placement: &canvasPlan{contours: base, square: true}, baseLayer: 1, contours: `{"strokes":[{"row":1,"color":"black","symbols":"♜♞♝♛♚♝♞♜"},{"row":2,"color":"black","symbols":"♟♟♟♟♟♟♟♟"},{"row":7,"color":"white","symbols":"♙♙♙♙♙♙♙♙"},{"row":8,"color":"white","symbols":"♖♘♗♕♔♗♘♖"}]}`}
	p.objects = p.catalog()
	saved := slices.Clone(p.objects.Objects)
	colors := map[string]string{"black": "blue", "white": "orange"}
	next := verifyStyleProjection(t, p, gridFromGeometry(base), colors)
	for i := range saved {
		saved[i].Color = colors[saved[i].Color]
	}
	if len(saved) != 32 || !slices.Equal(saved, next.objects.Objects) {
		t.Fatal("changed membership or position")
	}

	req := next.styleRequest(&canvasPlan{Edit: "recolor", paletteLimits: paletteLimits{Goal: "specified"}}, nil)
	var data struct {
		Groups     []paintGroup `json:"paint_order"`
		Background []string     `json:"background_colors"`
	}
	if json.Unmarshal([]byte(req.Messages[1].Content), &data) != nil || len(data.Groups) != 4 || !slices.Equal(data.Background, []string{"white", "black"}) {
		t.Fatal("missing role evidence")
	}
	for i, symbols := range []string{"♜♞♝♛♚♝♞♜", "♟♟♟♟♟♟♟♟", "♙♙♙♙♙♙♙♙", "♖♘♗♕♔♗♘♖"} {
		group := data.Groups[i]
		if group.Symbols != symbols || group.Members != 8 || !slices.Equal(group.Colors, []string{saved[i*8].Color}) {
			t.Fatal("symbol identity conflated with current paint", group)
		}
	}
}

func TestPaletteCellEvidence(t *testing.T) {
	for _, tc := range []struct {
		rows, columns int
		lines         bool
		counts        []int
		first         string
	}{
		{3, 5, false, []int{8, 7}, "gray"},
		{4, 3, false, []int{6, 6}, "gray"},
		{3, 5, true, nil, ""},
	} {
		g := gridLayout{Rows: tc.rows, Columns: tc.columns, Lines: tc.lines, First: "gray", Alternate: "green"}
		p := &canvasPlan{layout: &g, contours: g.geometry()}
		order := p.paintOrder()
		if len(order) != 1 || !slices.Equal(order[0].Counts, tc.counts) || order[0].TopLeft != tc.first || !slices.Equal(order[0].Colors, []string{"gray", "green"}) {
			t.Fatal("misreported pattern", tc, order)
		}
	}
}

func TestPaletteProtectedOrCancelled(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		m := &scriptModel{script: [][]llm.Delta{{{Done: true, Text: `{"changes":[]}`}}, {{Done: true, Text: `{"changes":[{"from":"red","to":"green"}]}`}}}}
		s := &session{provider: &Provider{model: m}}
		p := &canvasPlan{brush: "pen", contours: iconLayout, square: true}
		sk := &inkStream{progress: func(_ int, repair bool) {
			if repair {
				cancel()
			}
		}}
		r := &response{previous: p, priorInk: "prior", drawing: &canvasPlan{Edit: "recolor", paletteLimits: paletteLimits{Goal: "choose"}}}
		want, calls := "generation_failed", 1
		if !cancelled {
			r.drawing.Kept = p.styleColors()
			want, calls = "protected_palette", 0
		}
		reply, reason := s.patchStyle(ctx, r, sk, nil)
		cancel()
		if len(reply.ToolCalls) != 0 || sk.restyled != nil || reason == "" || r.styleIssue != want || len(m.requests()) != calls || sk.repairAttempted != cancelled {
			t.Fatalf("unsafe repair: issue=%s calls=%d repair=%t", r.styleIssue, len(m.requests()), sk.repairAttempted)
		}
	}
}

func TestPalettePermutationConstraints(t *testing.T) {
	p := &canvasPlan{brush: "pen", Color: "multicolor", square: true, contours: `{"strokes":[{"color":"red","path":"M100 200 L500 200 L500 800 L100 800 Z","bands":["orange","purple","cyan","orange"],"horizontal":true}]}`}
	edit := &canvasPlan{Edit: "recolor", paletteLimits: paletteLimits{Goal: "permute", Kept: []string{"purple"}}}
	colors := p.styleColors()
	req := p.styleRequest(edit, nil)
	var data struct {
		Destinations []string `json:"available_destinations"`
	}
	if json.Unmarshal([]byte(req.Messages[1].Content), &data) != nil || len(data.Destinations) != 2 || !slices.Contains(data.Destinations, "orange") || !slices.Contains(data.Destinations, "cyan") {
		t.Fatal("unexpected destination domain", data)
	}
	for _, trial := range []struct {
		changes map[string]string
		valid   bool
	}{
		{map[string]string{"cyan": "orange", "orange": "cyan"}, true},
		{map[string]string{"cyan": "orange", "orange": "green"}, false},
		{map[string]string{"cyan": "orange"}, false},
		{map[string]string{"purple": "cyan", "cyan": "purple"}, false},
	} {
		next, issue := p.evaluatePalette(edit, colors, trial.changes)
		if (issue == "") != trial.valid || (next != nil) != trial.valid {
			t.Fatal("wrong permutation authority", trial, issue)
		}
		if trial.valid && !slices.Equal(next.paintOrder()[0].Colors, []string{"cyan", "purple", "orange", "cyan"}) {
			t.Fatal("lost repeated band roles")
		}
	}
}

func TestPaletteImpossiblePermutationStopsBeforePlanning(t *testing.T) {
	p := &canvasPlan{brush: "pen", Color: "multicolor", square: true, contours: `{"strokes":[{"color":"red","path":"M100 200 L500 200 L500 800 L100 800 Z","bands":["orange","purple","cyan"]}]}`}
	for _, limits := range []paletteLimits{
		{Goal: "permute", Excluded: []string{"orange"}},
		{Goal: "permute", Kept: []string{"purple", "cyan"}},
		{Goal: "permute", Excluded: []string{"orange", "cyan", "purple"}},
	} {
		m := &scriptModel{}
		s := &session{provider: &Provider{model: m}}
		r := &response{previous: p, priorInk: "prior", drawing: &canvasPlan{Edit: "recolor", paletteLimits: limits}}
		sk := new(inkStream)
		reply, reason := s.patchStyle(t.Context(), r, sk, nil)
		if reason != "unresolved_style" || r.styleIssue != "constraint_conflict" || len(m.requests()) != 0 || sk.attempted || sk.repairAttempted || len(reply.ToolCalls) != 0 || sk.restyled != nil {
			t.Fatalf("impossible permutation planned: %v (%s)", limits, r.styleIssue)
		}
	}
}
