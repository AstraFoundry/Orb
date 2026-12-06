package proactive

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"orb.local/core/proactive"
)

func TestDashScopeCommitsMediaBeforeRequestingText(t *testing.T) {
	serverErr := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverErr <- mockDashScope(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := DashScope{
		Endpoint: "ws" + strings.TrimPrefix(server.URL, "http"), Model: "test-omni",
		Key: func(context.Context) (string, error) { return "test-key", nil },
	}
	answer, err := client.Evaluate(ctx, proactive.MonitorRequest{
		Instruction: "Tell me when rain is visible.",
		Clip:        proactive.Clip{Images: [][]byte{[]byte("first"), []byte("second")}},
	})
	if serverErr := <-serverErr; serverErr != nil {
		t.Fatal(serverErr)
	}
	if err != nil || answer != "Reply: Rain is visible." {
		t.Fatalf("evaluation: %q, %v", answer, err)
	}
}

func mockDashScope(w http.ResponseWriter, r *http.Request) error {
	if r.URL.Query().Get("model") != "test-omni" || r.Header.Get("Authorization") != "Bearer test-key" {
		http.Error(w, "bad handshake", http.StatusUnauthorized)
		return fmt.Errorf("missing test model or auth")
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	// A two-second PCM chunk is larger than the library's default 32 KiB frame.
	conn.SetReadLimit(1 << 20)
	wire := monitorWire{ctx: r.Context(), conn: conn}
	if err := wire.write("session.created", nil); err != nil {
		return err
	}
	for _, kind := range []string{"session.update", "input_audio_buffer.append", "input_image_buffer.append", "input_audio_buffer.append", "input_image_buffer.append", "input_audio_buffer.commit", "response.create"} {
		var event map[string]any
		if err := wsjson.Read(r.Context(), conn, &event); err != nil {
			return err
		}
		if event["type"] != kind {
			return fmt.Errorf("event order: got %v, want %s", event["type"], kind)
		}
		switch kind {
		case "session.update":
			session := event["session"].(map[string]any)
			if session["tool_choice"] != "none" || session["turn_detection"] != nil ||
				session["video"].(map[string]any)["input"].(map[string]any)["representation_compact"] != "normal" {
				return fmt.Errorf("unbounded monitor session")
			}
			if err := wire.write("session.updated", nil); err != nil {
				return err
			}
		case "input_audio_buffer.commit":
			if err := wire.write("input_audio_buffer.committed", nil); err != nil {
				return err
			}
		}
	}
	if err := wire.write("response.created", map[string]any{"response": map[string]string{"id": "matched"}}); err != nil {
		return err
	}
	if err := wire.write("response.text.delta", map[string]any{"response_id": "unrelated", "delta": "ignore"}); err != nil {
		return err
	}
	if err := wire.write("response.output_text.delta", map[string]any{"response_id": "matched", "delta": "Reply: Rain is visible."}); err != nil {
		return err
	}
	return wire.write("response.done", map[string]any{"response": map[string]string{"id": "matched", "status": "completed"}})
}

func TestLiveDashScopeMonitor(t *testing.T) {
	model, key := os.Getenv("ORB_IT_MONITOR_MODEL"), os.Getenv("DASHSCOPE_API_KEY")
	if os.Getenv("ORB_IT") != "1" || model == "" || key == "" {
		t.Skip("set ORB_IT, ORB_IT_MONITOR_MODEL, and DASHSCOPE_API_KEY to exercise the native monitor")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	provider := DashScope{Model: model, Endpoint: os.Getenv("ORB_IT_MONITOR_ENDPOINT"), Key: func(context.Context) (string, error) { return key, nil }}
	action, err := provider.Evaluate(ctx, proactive.MonitorRequest{
		Instruction: "Only reply if a person is speaking. Otherwise return wait.",
		Clip:        proactive.Clip{PCM: make([]byte, proactive.AudioSampleRate*4)},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, clear, err := proactive.ParseMonitorAction(action, false)
	if err != nil || !clear {
		t.Fatal("silence should produce wait")
	}
}
