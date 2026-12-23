package cascade

import (
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestGridShapeHintStillResolvesLiteralMembers(t *testing.T) {
	s, m := openFeedbackGrid(t,
		[]llm.Delta{{Done: true, Text: `{"mode":"ink","drawing":{"edit":"add_detail","brush":"shape","layer":1,"color":"multicolor","connected":false}}`}},
		[]llm.Delta{{Done: true, Text: `{"count":2}`}},
		[]llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{geometryCall("points", `{"strokes":[{"cell":"a1","color":"green","symbol":"◆"},{"cell":"c3","color":"red","symbol":"◆"}]}`)}}},
	)
	if err := s.SendText("Place two ◆ symbols at A1 and C3 in green and red."); err != nil {
		t.Fatal(err)
	}
	ev := waitEvent(t, s, realtime.ToolCall)
	if err := s.RespondTool(ev.CallID, readyFor(t, ev)); err != nil {
		t.Fatal(err)
	}
	waitEvent(t, s, realtime.ResponseDone)
	state, _ := s.canvasFacts()
	if state == nil || state.Committed == nil || state.Committed.objects == nil || len(state.Committed.objects.Objects) != 2 {
		t.Fatal("literal symbols lost")
	}
	for _, o := range state.Committed.objects.Objects {
		if o.Symbol != "◆" {
			t.Fatal("rendered a substitute path")
		}
	}
	requests := m.requests()
	if len(requests) < 4 || requests[2].Tools[0].Name != "plan_placement" || !strings.Contains(requests[2].Messages[1].Content, "◆") {
		t.Fatal("shape hint bypassed placement resolution")
	}
}
