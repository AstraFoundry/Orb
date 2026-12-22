package cascade

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"orb.local/core/llm"
	"orb.local/core/realtime"
)

func TestGeometryFailureDiagnostics(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	const prefix = `{"points":["123,456","170,500",`
	const draft = prefix + `"1010,560"]}`
	const valid = prefix + `"950,560"]}`
	call := func(raw string) llm.ToolCall {
		return llm.ToolCall{Name: realtime.AnnotateScreen, ID: "private-call", Arguments: raw}
	}
	preview := call(prefix)
	tail := call(strings.TrimPrefix(draft, prefix))
	fragment := llm.Delta{ArgumentFragment: &preview}
	final := func(raw string) llm.Delta {
		return llm.Delta{Done: true, ToolCalls: []llm.ToolCall{call(raw)}}
	}
	for _, tc := range []struct {
		reason string
		stream []llm.Delta
		acks   int
	}{
		{"stream_incomplete", []llm.Delta{fragment}, 1},
		{"stream_mismatch", []llm.Delta{fragment, final(valid)}, 1},
		{"missing_final_call", []llm.Delta{fragment, {Done: true}}, 1},
		{"invalid_scene", []llm.Delta{fragment, {ArgumentFragment: &tail}, final(draft)}, 1},
		{"invalid_point_list", []llm.Delta{final(`{"points":"private-label"}`)}, 0},
		{"invalid_batch", []llm.Delta{{Done: true, ToolCalls: []llm.ToolCall{call(valid), call(valid)}}}, 0},
		{"repaired", []llm.Delta{fragment, {ArgumentFragment: &tail}, final(draft)}, 1},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			log.Reset()
			model := &scriptModel{script: [][]llm.Delta{tc.stream}}
			if tc.reason == "repaired" {
				model.script = append(model.script, []llm.Delta{final(`{"points":["950,560"]}`)})
			}
			s := session{provider: &Provider{model: model}}
			req := llm.Request{Tools: []llm.Tool{{Name: realtime.AnnotateScreen}}}
			p := &inkStream{display: turnContext{}.displayStyle(), send: func(raw string) string {
				var packet inkPacket
				if err := json.Unmarshal([]byte(raw), &packet); err != nil {
					t.Fatal(err)
				}
				return inkAck(packet.Ink)
			}}
			_, err := s.streamResponse(t.Context(), req, nil, nil, false, &windowHistory{}, p, deliveryGate{})
			if p.seq != tc.acks {
				t.Fatalf("expected %d preview acknowledgements, got %d", tc.acks, p.seq)
			}
			if tc.reason == "repaired" {
				if err != nil || log.Len() != 0 || len(model.requests()) != 2 {
					t.Fatalf("successful correction reported a failure: %v %s", err, log.String())
				}
				return
			}
			if !errors.Is(err, errDrawingProtocol) || err.Error() != errDrawingProtocol.Error()+": "+tc.reason {
				t.Fatal(err)
			}
			var event struct {
				Reason, Format string
				Acks           int `json:"preview_acks"`
			}
			if json.Unmarshal(log.Bytes(), &event) != nil || event.Reason != tc.reason || event.Format != "points" || event.Acks != tc.acks {
				t.Fatal(log.String())
			}
			if strings.Contains(log.String(), "private-") || strings.Contains(log.String(), "123,456") {
				t.Fatal("drawing or call data leaked into diagnostics")
			}
		})
	}
}
