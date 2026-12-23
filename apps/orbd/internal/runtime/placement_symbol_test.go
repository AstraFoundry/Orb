package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// Script the decision, not the host. The same annotation must survive
// projection, catalog publication and a later object-only move.
type placedItemScript struct {
	grid, placement                    string
	plan                               bool
	selects, counts, placements, edits int
}

func (m *placedItemScript) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) != 1 || req.WindowPreview != nil {
		return nil, fmt.Errorf("unexpected placement scope")
	}
	name := req.Tools[0].Name
	var args string
	switch name {
	case "verify_member_change":
		args = `{"authority":"unconditional","decision":"accept"}`
	case "select_context":
		m.selects++
		switch m.selects {
		case 1:
			args = `{"mode":"ink","drawing":{"edit":"add_separate","grid":` + m.grid + `,"caption":"Grid."}}`
		case 2:
			args = `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"symbol_count":1,"color":"black","caption":"Placed."}}`
			if m.plan {
				args = strings.Replace(args, `"symbol_count":1,`, "", 1)
			}
		case 3:
			args = `{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"design":"Move right","caption":"Moved."}}`
		}
	case "plan_placement":
		m.counts++
		args = `{"count":1}`
	case realtime.AnnotateScreen:
		m.placements++
		if m.placements > 1 {
			return nil, fmt.Errorf("unexpected geometry regeneration")
		}
		strokes := req.Tools[0].Parameters["properties"].(map[string]any)["strokes"].(map[string]any)
		props := strokes["items"].(map[string]any)["properties"].(map[string]any)
		if strokes["maxItems"] != 1 || props["row"] != nil || props["row_from_bottom"] == nil || props["column"] == nil || props["symbol"] == nil || props["symbols"] != nil || props["path"] != nil {
			return nil, fmt.Errorf("expected one explicitly addressed symbol")
		}
		args = `{"strokes":[` + m.placement + `]}`
	case "edit_object":
		m.edits++
		args = `{"id":1,"shift":"right","distance":1}`
	}
	if args == "" {
		return nil, fmt.Errorf("unexpected step %s", name)
	}
	out := make(chan llm.Delta, 1)
	out <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{ID: "proposal", Name: name, Arguments: args}}}
	close(out)
	return out, nil
}

func TestSingleGridItemAndMove(t *testing.T) {
	for _, tc := range []struct {
		name, grid, placement, glyph string
		x, y, nextX                  int
		plan                         bool
	}{
		{"intersection", `{"lines":true,"rows":19,"columns":19,"first":"yellow","alternate":"black","dot_inset":4}`, `{"row_from_bottom":4,"column":4,"symbol":"●","color":"black"}`, "●", 247, 753, 289, false},
		{"edge", `{"lines":true,"rows":13,"columns":13,"first":"gray","alternate":"white"}`, `{"row_from_bottom":7,"column":1,"symbol":"▲","color":"black"}`, "▲", 131, 500, 192, true},
		{"checker", `{"rows":3,"columns":5,"first":"yellow","alternate":"white"}`, `{"row_from_bottom":2,"column":1,"symbol":"★","color":"black"}`, "★", 180, 500, 340, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m := &placedItemScript{grid: tc.grid, placement: tc.placement, plan: tc.plan}
				run := runLayeredInk(t, m, "Draw the grid.", "Place one mark.", "Move it one position right.")
				if m.selects != 3 || m.placements != 1 || m.edits != 1 || m.counts != map[bool]int{true: 1, false: 0}[tc.plan] {
					t.Fatal("unexpected model calls", m)
				}
				for i, want := range []int{tc.x, tc.nextX} {
					pts := run.commits[i+1].Marks[1].Points
					if len(pts) != 2 || pts[0].Glyph != tc.glyph || pts[0].Color != "black" || pts[0].X+pts[1].X != 2*want || pts[0].Y+pts[1].Y != 2*tc.y {
						t.Fatal("incorrect projected mark", i, pts)
					}
				}
			})
		})
	}
}
