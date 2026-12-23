package runtime

import (
	"context"
	"fmt"
	"math"
	"strings"
	"testing"
	"testing/synctest"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

// These two descriptions share the same display coordinates but arrive as
// distinct provider representations. Neither the edit nor the grader can
// depend on the selector remembering which one was used.
type coordinateModel struct {
	geometry                      string
	radius                        int
	turn, draws, edits, decisions int
}

func (m *coordinateModel) Stream(_ context.Context, req llm.Request) (<-chan llm.Delta, error) {
	if len(req.Tools) != 1 || req.WindowPreview != nil {
		return nil, fmt.Errorf("unexpected scope")
	}
	name := req.Tools[0].Name
	var args string
	switch name {
	case "plan_placement":
		if m.turn != 2 || m.draws != 1 || !strings.Contains(req.Messages[1].Content, "Add a purple point.") {
			return nil, fmt.Errorf("unexpected representation proposal")
		}
		m.decisions++
		args = `{"count":0}`
	case "verify_member_change":
		args = `{"authority":"unconditional","decision":"accept"}`
		if _, required := req.Tools[0].Parameters["properties"].(map[string]any)["reference"]; required {
			if m.turn != 4 || !strings.Contains(req.Messages[1].Content, `"last_mover"`) {
				return nil, fmt.Errorf("unexpected movement reference")
			}
			args = `{"authority":"unconditional","decision":"accept","reference":"independent"}`
		}
	case "select_context":
		m.turn++
		switch m.turn {
		case 1:
			args = `{"mode":"ink","drawing":{"edit":"add_separate","brush":"shape","color":"multicolor","caption":"Plot."}}`
		case 2:
			args = `{"mode":"ink","drawing":{"edit":"add_detail","layer":1,"brush":"shape","color":"purple","caption":"Point."}}`
		case 3, 4:
			args = `{"mode":"ink","drawing":{"edit":"edit_object","layer":2,"caption":"Moved."}}`
		}
	case realtime.AnnotateScreen:
		m.draws++
		switch m.draws {
		case 1:
			args = m.geometry
		case 2:
			if !strings.Contains(req.Messages[1].Content, `"coordinate_grid"`) {
				return nil, fmt.Errorf("missing confirmed frame")
			}
			args = fmt.Sprintf(`{"strokes":[{"kind":"circle","fill":true,"color":"purple","points":[500,500,%d],"cells":["2,2"]}]}`, m.radius)
		}
	case "edit_object":
		m.edits++
		if !strings.Contains(req.Messages[1].Content, `"kind":"circle"`) {
			return nil, fmt.Errorf("shape identity lost")
		}
		if m.edits == 1 {
			args = `{"id":1,"shift":"right","distance":2}`
		} else {
			args = `{"id":1,"shift":"up","distance":1}`
		}
	}
	if args == "" {
		return nil, fmt.Errorf("unexpected %s", name)
	}
	out := make(chan llm.Delta, 1)
	out <- llm.Delta{Done: true, ToolCalls: []llm.ToolCall{{Name: name, ID: "same-provider-id", Arguments: args}}}
	close(out)
	return out, nil
}

func TestRetainedShapeGridCoordinates(t *testing.T) {
	var lines []string
	line := func(x, y, endX, endY int) {
		lines = append(lines, fmt.Sprintf(`{"kind":"line","color":"gray","fill":false,"points":[%d,%d,%d,%d]}`, x, y, endX, endY))
	}
	lines = append(lines, `{"kind":"rect","points":[100,200,900,800],"color":"white","fill":true}`)
	for x := 180; x <= 820; x += 160 {
		line(x, 700, x, 300)
	}
	for y := 300; y <= 700; y += 200 {
		line(180, y, 820, y)
	}
	for name, initial := range map[string]string{
		"lines": `{"strokes":[` + strings.Join(lines, ",") + `]}`,
		"tiles": `{"strokes":[{"kind":"rect","points":[100,200,900,800],"color":"white","fill":true,"tiles":{"lines":true,"rows":3,"columns":5,"alternate":"gray"}}]}`,
	} {
		for _, radius := range []int{100, 225, 400} {
			t.Run(fmt.Sprintf("%s/radius-%d", name, radius), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					model := &coordinateModel{geometry: initial, radius: radius}
					h := runLayeredInk(t, model, "Draw a coordinate plot.", "Add a purple point.", "Move it two columns right.", "Move it up one row.")
					if model.decisions != 1 || model.draws != 2 || model.edits != 2 {
						t.Fatal("regenerated a retained shape")
					}
					for i, want := range [][2]int{{640, 500}, {960, 500}, {960, 300}} {
						paths := openingPaths(h.commits[i+1].Marks[1])
						if len(paths) != 1 || !paths[0].fill || paths[0].color != "purple" || openingColor(paths, float64(want[0]), float64(want[1])) != "purple" {
							t.Fatal("missing solid mark", i)
						}
						for _, p := range paths[0].points {
							d := math.Hypot(float64(p.X-want[0]), float64(p.Y-want[1]))
							if math.Abs(d-160*float64(radius)/1000) > 1.5 {
								t.Fatalf("turn %d warped or drifted at %d,%d", i+2, p.X, p.Y)
							}
						}
					}
				})
			})
		}
	}
}
