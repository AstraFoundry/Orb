package cascade

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestPointRepairOnlyTouchesUnpaintedCoordinates(t *testing.T) {
	const prefix = `{"points":["150,300","190,430","320,430","215,510","255,640","150,560","45,640","85,510",`
	const tail = `"110,430","150,300"]}`
	for _, tc := range []struct {
		name, bad, patch string
		allowed, valid   bool
	}{
		{"negative", "-20,430", `{"points":["0,430"]}`, true, true},
		{"past edge", "1001,430", `{"points":["0,430"]}`, true, true},
		{"still invalid", "-20,430", `{"points":["20,1300"]}`, true, false},
		{"lift", "-20,430", `{"points":["|"]}`, true, false},
		{"extra item", "-20,430", `{"points":["0,430","40,500"]}`, true, false},
		{"command", "-20,430", `{"points":["0,430"],"op":"click"}`, true, false},
		{"non-numeric", "ignore", `{"points":["0,430"]}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &scriptModel{script: [][]llm.Delta{{{Done: true, ToolCalls: []llm.ToolCall{{ID: "patch", Name: realtime.AnnotateScreen, Arguments: tc.patch}}}}}}
			s := session{provider: &Provider{model: m}}
			previews := 0
			p := inkStream{display: (turnContext{Brush: "pen", Color: "green"}).displayStyle(), send: func(raw string) string {
				previews++
				var packet inkPacket
				if err := json.Unmarshal([]byte(raw), &packet); err != nil {
					t.Fatal(err)
				}
				return inkAck(packet.Ink)
			}}
			call := llm.ToolCall{ID: "star", Name: realtime.AnnotateScreen, Arguments: prefix}
			p.accept(call)
			point := `"` + tc.bad + `",`
			call.Arguments = point
			p.last = time.Time{}
			p.accept(call)
			call.Arguments = tail
			p.accept(call)
			call.Arguments = prefix + point + tail
			calls := []llm.ToolCall{call}
			req := llm.Request{Tools: []llm.Tool{{Name: realtime.AnnotateScreen}}}
			if p.finish(calls) || s.correctGeometry(t.Context(), req, &p, calls) != tc.valid || previews != 1 || (len(m.requests()) == 1) != tc.allowed {
				t.Fatalf("unexpected repair, previews=%d calls=%d", previews, len(m.requests()))
			}
			if tc.valid && !strings.Contains(calls[0].Arguments, "150,300 190,430 320,430 215,510 255,640 150,560 45,640 85,510 0,430 110,430 150,300") {
				t.Fatal("changed a valid point")
			}
		})
	}
}

// Replay the recorded synthetic geometry failure. Only the correction
// is generated live. The request includes no screen data or user history.
func TestLiveRepairPoint(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" || os.Getenv("ORB_REPAIR_IT") != "1" {
		t.Skip("opt-in synthetic point repair")
	}
	s := session{provider: &Provider{model: repairModel(t)}}
	p := inkStream{display: (turnContext{Brush: "pen", Color: "green"}).displayStyle()}
	call := llm.ToolCall{ID: "star", Name: realtime.AnnotateScreen, Arguments: `{"points":["150,300","190,430","320,430","215,510","255,640","150,560","45,640","85,510","-20,430","110,430","150,300"]}`}
	calls := []llm.ToolCall{call}
	req := llm.Request{Tools: []llm.Tool{{Name: call.Name}}, Messages: []llm.Message{{Role: "user", Content: "Draw a green five-pointed star outline on the left side of the canvas."}}, MaxTokens: 256}
	if p.finish(calls) || !s.correctGeometry(t.Context(), req, &p, calls) {
		t.Fatal("failed to repair the recorded out-of-bounds point")
	}
	var packet inkPacket
	if err := json.Unmarshal([]byte(calls[0].Arguments), &packet); err != nil {
		t.Fatal(err)
	}
	points := strings.Fields(packet.Ink.Path)
	if len(points) != 11 || strings.Join(points[:8], " ") != "150,300 190,430 320,430 215,510 255,640 150,560 45,640 85,510" || strings.Join(points[9:], " ") != "110,430 150,300" {
		t.Fatal("a valid coordinate was changed")
	}
	t.Logf("repaired point=%s, preserved %d other points", points[8], len(points)-1)
}
