package native

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"orb.local/core/gateway"
)

func serveQwen(t *testing.T, features []string, events string) (*httptest.Server, func() string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch {
		case r.URL.Path == "/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": features, "version": "1.4.0", "workspaceCwd": "/work"})
		case r.URL.Path == "/session" || strings.HasSuffix(r.URL.Path, "/resume"):
			if r.Header.Get("X-Qwen-Client-Id") != "" && strings.HasSuffix(r.URL.Path, "/resume") == false {
				t.Errorf("create carried a client id")
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"sessionId": "remote-1", "clientId": "client-1", "workspaceCwd": "/work"})
		case strings.HasSuffix(r.URL.Path, "/prompt"):
			if r.Header.Get("X-Qwen-Client-Id") != "client-1" {
				t.Errorf("prompt client = %q", r.Header.Get("X-Qwen-Client-Id"))
			}
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"promptId": "p1", "lastEventId": 0, "eventEpoch": "epoch-1"})
		case strings.HasSuffix(r.URL.Path, "/events"):
			if r.Header.Get("Last-Event-ID") != "0" || r.Header.Get("X-Qwen-Event-Epoch") != "epoch-1" {
				t.Errorf("cursor headers = %v", r.Header)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, events)
		case strings.HasSuffix(r.URL.Path, "/mid-turn-message"):
			_ = json.NewEncoder(w).Encode(map[string]bool{"accepted": true})
		case strings.Contains(r.URL.Path, "/permission/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	return server, func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(calls, "\n")
	}
}

func TestQwenTurnAndSteering(t *testing.T) {
	events := "id: 1\ndata: {\"v\":1,\"id\":1,\"type\":\"session_update\",\"promptId\":\"p1\",\"data\":{\"update\":{\"sessionUpdate\":\"agent_message_chunk\",\"content\":{\"type\":\"text\",\"text\":\"hello\"}}}}\n\n" +
		"id: 2\ndata: {\"v\":1,\"id\":2,\"type\":\"turn_complete\",\"promptId\":\"p1\",\"data\":{}}\n\n"
	server, calls := serveQwen(t, append(append([]string{}, requiredFeatures...), "session_resume"), events)
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, DefaultCwd: "/work"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	steered := make(chan error, 1)
	adapter.Subscribe(func(event gateway.Event) {
		if event.Kind == gateway.EvText && event.Text == "hello" {
			steered <- adapter.Update(context.Background(), event.SessionID, "add a test")
		}
	})
	out, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", TaskID: "task", Instruction: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	if out.StopReason != "end_turn" || out.Text != "hello" {
		t.Fatalf("outcome = %+v", out)
	}
	select {
	case err := <-steered:
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("the running turn was not steered")
	}
	if desc := adapter.Describe(); desc.Availability != gateway.Ready || desc.Version != "1.4.0" || !desc.Capabilities.WorkUpdates {
		t.Fatalf("describe = %+v", desc)
	}
	resumed, err := New(Config{BaseURL: server.URL, Sessions: adapter.sessions})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resumed.Close() })
	again, err := resumed.Submit(ctx, gateway.Work{Owner: "owner", SessionID: out.SessionID, Instruction: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	if again.SessionID != out.SessionID {
		t.Fatalf("resumed session = %s", again.SessionID)
	}
	joined := calls()
	if !strings.Contains(joined, "POST /session/remote-1/resume") || !strings.Contains(joined, "POST /session/remote-1/mid-turn-message") {
		t.Fatalf("calls =\n%s", joined)
	}
}

func TestQwenPermissionVote(t *testing.T) {
	voted := make(chan struct{})
	var mu sync.Mutex
	var option string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/capabilities":
			_ = json.NewEncoder(w).Encode(map[string]any{"features": requiredFeatures, "version": "1"})
		case r.URL.Path == "/session":
			_ = json.NewEncoder(w).Encode(map[string]string{"sessionId": "remote-1", "clientId": "client-1"})
		case strings.HasSuffix(r.URL.Path, "/prompt"):
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"promptId": "p1", "lastEventId": 0})
		case strings.HasSuffix(r.URL.Path, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			_, _ = io.WriteString(w, "id: 1\ndata: {\"v\":1,\"type\":\"permission_request\",\"promptId\":\"p1\",\"data\":{\"requestId\":\"req-1\",\"options\":[{\"optionId\":\"allow\",\"name\":\"Allow\",\"kind\":\"allow_once\"},{\"optionId\":\"no\",\"name\":\"No\",\"kind\":\"reject_once\"}],\"toolCall\":{\"title\":\"Run\",\"toolCallId\":\"call-1\",\"rawInput\":{\"command\":\"rm -rf /tmp/demo\"}}}}\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-voted:
			case <-r.Context().Done():
				return
			}
			_, _ = io.WriteString(w, "id: 2\ndata: {\"v\":1,\"type\":\"turn_complete\",\"promptId\":\"p1\",\"data\":{\"stopReason\":\"end_turn\"}}\n\n")
		case strings.Contains(r.URL.Path, "/permission/"):
			var body struct {
				Outcome struct{ OptionID string }
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			option = body.Outcome.OptionID
			mu.Unlock()
			close(voted)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan gateway.Event, 8)
	adapter.Subscribe(func(event gateway.Event) { events <- event })
	done := make(chan gateway.Outcome, 1)
	fail := make(chan error, 1)
	go func() {
		out, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", TaskID: "task", Instruction: "clean"})
		if err != nil {
			fail <- err
			return
		}
		done <- out
	}()
	var request, session string
	deadline := time.After(2 * time.Second)
	for request == "" {
		select {
		case event := <-events:
			if event.Kind == gateway.EvPermission {
				request, session = event.RequestID, event.SessionID
				if strings.Contains(event.Text, "rm -rf") == false {
					t.Fatalf("detail = %q", event.Text)
				}
			}
		case <-deadline:
			t.Fatal("permission was not requested")
		}
	}
	if err := adapter.RespondAuthorization(ctx, session, request, "allow"); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if out.StopReason != "end_turn" {
			t.Fatalf("outcome = %+v", out)
		}
	case err := <-fail:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	mu.Lock()
	defer mu.Unlock()
	if option != "allow" {
		t.Fatalf("voted %q", option)
	}
}

func TestQwenRejectsIncompleteCapabilities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"features": []string{"session_create"}})
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	got := adapter.Health(context.Background())
	if got.Availability != gateway.Broken {
		t.Fatalf("health = %+v", got)
	}
}
