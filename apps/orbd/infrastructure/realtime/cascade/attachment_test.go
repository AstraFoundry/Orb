package cascade

import (
	"encoding/json"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestAttachment(t *testing.T) {
	// The first two records preserve the failed illustration's actual
	// gap between the supporting rectangle and the lowest curved petal.
	for _, tc := range []struct {
		name, source, body  string
		fill, connect, join bool
	}{
		{"recorded gap", "M 486 520 L 514 520 L 514 900 L 486 900 Z", "M 500 300 Q 500 400 500 470 Q 470 400 500 300 Z", true, true, true},
		{"rounded base", "M 488 560 L 512 560 L 512 860 Q 500 872 488 860 Z", "M 500 300 Q 500 420 500 480 Q 460 420 500 300 Z", true, true, true},
		{"tapered base", "M 494 520 L 506 520 L 508 900 L 492 900 Z", "M 500 300 Q 500 400 500 470 Q 470 400 500 300 Z", true, true, true},
		{"broad post", "M 455 700 L 545 700 L 545 880 Q 500 900 455 880 Z", "M 500 250 L 640 470 L 560 470 L 700 660 L 300 660 L 440 470 L 360 470 Z", true, true, true},
		{"partial overlap", "M 455 700 L 545 700 L 545 880 Q 500 900 455 880 Z", "M 500 250 L 520 660 L 480 660 Z", true, true, false},
		{"horizontal", "M 100 230 L 500 230", "M 540 130 L 660 130 L 660 300 L 540 300 Z", false, true, true},
		{"diagonal", "M 100 100 L 410 410", "M 430 400 L 560 400 L 560 490 L 430 490 Z", false, true, true},
		{"intentional space", "M 100 230 L 500 230", "M 540 130 L 660 130 L 660 300 L 540 300 Z", false, false, false},
		{"overlap", "M 100 230 L 570 230", "M 540 130 L 660 130 L 660 300 L 540 300 Z", false, true, false},
		{"remote", "M 100 230 L 300 230", "M 540 130 L 660 130 L 660 300 L 540 300 Z", false, true, false},
		{"off axis", "M 100 100 L 500 100", "M 540 130 L 660 130 L 660 300 L 540 300 Z", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"strokes": []any{map[string]any{"color": "green", "fill": tc.fill, "path": tc.source}, map[string]any{"color": "yellow", "fill": true, "path": tc.body}}})
			s := inkStream{connected: tc.connect, display: (turnContext{Color: "multicolor"}).displayStyle(), send: func(data string) string {
				var pkt inkPacket
				if json.Unmarshal([]byte(data), &pkt) != nil {
					t.Fatal("packet")
				}
				return inkAck(pkt.Ink)
			}}
			call := llm.ToolCall{Name: realtime.AnnotateScreen, ID: "call", Arguments: string(raw)}
			s.accept(llm.ToolCall{Name: call.Name, ID: call.ID, Arguments: strings.Split(call.Arguments, "},")[0] + "},"})
			if !s.attempted {
				t.Fatal("no preview")
			}
			s.accept(llm.ToolCall{Name: call.Name, ID: call.ID, Arguments: call.Arguments[s.buf.Len():]})
			if !s.finishDisplay([]llm.ToolCall{call}) {
				t.Fatal("rejected scene")
			}
			paths, ok := contours(s.contours, true, 0)
			if !ok || (len(paths) == 3) != tc.join {
				t.Fatal(paths)
			}
			if tc.name == "recorded gap" && !strings.Contains(paths[2], "514,470") {
				t.Fatal(paths[2])
			}
		})
	}
}

func TestAttachmentDoesNotExtendStripes(t *testing.T) {
	const raw = `{"strokes":[{"fill":true,"color":"blue","path":"M 400 130 L 500 130 L 500 500 L 400 500 Z","bands":["red","blue"]},{"fill":true,"color":"green","path":"M 380 540 L 560 540 L 560 570 L 380 570 Z"}]}`
	paths, ok := contours(raw, true, 0)
	if !ok {
		t.Fatal("invalid test geometry")
	}
	path := strings.Join(paths, " | ")
	got, _ := attachSupports(*(turnContext{Color: "multicolor"}).displayStyle(), path, raw)
	if path != got {
		t.Fatal("attached a decorative stripe")
	}
}
