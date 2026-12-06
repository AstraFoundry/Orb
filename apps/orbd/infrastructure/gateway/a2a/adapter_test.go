package a2a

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

func TestSelectBindingRejectsDowngrade(t *testing.T) {
	card := agentCard{ProtocolVersion: "1.0", URL: "http://example.com/rpc", PreferredTransport: "JSONRPC"}
	if _, err := card.selectBinding("https://example.com/.well-known/agent-card.json"); err == nil {
		t.Fatal("https card accepted an http endpoint")
	}
	card.SupportedInterfaces = []agentInterface{{URL: "https://example.com/rpc", ProtocolBinding: "JSONRPC", ProtocolVersion: "0.3.0"}}
	got, err := card.selectBinding("https://example.com/.well-known/agent-card.json")
	if err != nil || !got.legacy || got.endpoint != "https://example.com/rpc" {
		t.Fatalf("binding = %+v %v", got, err)
	}
}

func TestSubmitMessageAndContinueContext(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	var contexts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "agent-card.json") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "Research", "version": "1.2.0", "protocolVersion": "1.0",
				"defaultInputModes": []string{"text/plain", "image/png"},
				"supportedInterfaces": []map[string]string{{
					"url": "http://" + r.Host + "/rpc", "protocolBinding": "JSONRPC", "protocolVersion": "1.0",
				}},
			})
			return
		}
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		message, _ := req.Params["message"].(map[string]any)
		mu.Lock()
		methods = append(methods, req.Method)
		if id, _ := message["contextId"].(string); id != "" {
			contexts = append(contexts, id)
		}
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": req.ID,
			"result": map[string]any{"message": map[string]any{
				"role": "ROLE_AGENT", "contextId": "ctx-1",
				"parts": []map[string]string{{"text": "done"}},
			}},
		})
	}))
	defer server.Close()

	adapter, err := New(Config{ID: "remote:research", CardURL: server.URL, PollInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if got := adapter.Health(ctx); got.Availability != gateway.Ready || got.Name != "Research" || !got.Capabilities.Images || got.Capabilities.WorkUpdates {
		t.Fatalf("health = %+v", got)
	}
	first, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", TaskID: "task-1", Instruction: "look"})
	if err != nil {
		t.Fatal(err)
	}
	if first.StopReason != "end_turn" || first.Text != "done" || first.SessionID == "" {
		t.Fatalf("first = %+v", first)
	}
	second, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", TaskID: "task-2", SessionID: first.SessionID, Instruction: "continue"})
	if err != nil {
		t.Fatal(err)
	}
	if second.SessionID != first.SessionID {
		t.Fatalf("session changed to %s", second.SessionID)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(methods) != 2 || methods[0] != "SendMessage" || len(contexts) != 1 || contexts[0] != "ctx-1" {
		t.Fatalf("methods %v contexts %v", methods, contexts)
	}
	if _, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", SessionID: "missing", Instruction: "no"}); err != gateway.ErrSession {
		t.Fatalf("unknown session err = %v", err)
	}
	if err := adapter.Update(ctx, first.SessionID, "steer"); err != gateway.ErrUnsupported {
		t.Fatalf("update err = %v", err)
	}
}

func TestStreamingTaskCompletesFromTheEventStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "agent-card.json") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "Research", "protocolVersion": "1.0",
				"capabilities": map[string]bool{"streaming": true},
				"supportedInterfaces": []map[string]string{{
					"url": "http://" + r.Host + "/rpc", "protocolBinding": "JSONRPC", "protocolVersion": "1.0",
				}},
			})
			return
		}
		var req rpcRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method != "SendStreamingMessage" {
			t.Errorf("method = %s", req.Method)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		task := func(state, text string) string {
			raw, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0", "id": req.ID,
				"result": map[string]any{
					"id": "remote-1", "contextId": "ctx-1",
					"status": map[string]any{"state": state, "message": map[string]any{"parts": []map[string]string{{"text": text}}}},
				},
			})
			return "data: " + string(raw) + "\n\n"
		}
		_, _ = io.WriteString(w, task("TASK_STATE_WORKING", "searching")+task("TASK_STATE_COMPLETED", "found"))
	}))
	defer server.Close()
	adapter, err := New(Config{ID: "remote:research", CardURL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adapter.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", TaskID: "t", Instruction: "search"})
	if err != nil {
		t.Fatal(err)
	}
	if out.StopReason != "end_turn" || out.Text != "found" {
		t.Fatalf("outcome = %+v", out)
	}
}

func TestInputRequiredThenCompleted(t *testing.T) {
	var phase int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "agent-card.json") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "Research", "protocolVersion": "0.3.0",
				"supportedInterfaces": []map[string]string{{
					"url": "http://" + r.Host + "/rpc", "protocolBinding": "JSONRPC", "protocolVersion": "0.3.0",
				}},
			})
			return
		}
		var req rpcRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		phase++
		result := map[string]any{
			"id": "remote-1", "contextId": "ctx-9",
			"status": map[string]any{"state": "TASK_STATE_INPUT_REQUIRED", "message": map[string]any{
				"parts": []map[string]string{{"text": "Which repo?"}},
			}},
		}
		if phase > 1 {
			if req.Method != "message/send" {
				t.Errorf("method = %s", req.Method)
			}
			result["status"] = map[string]any{"state": "TASK_STATE_COMPLETED", "message": map[string]any{
				"parts": []map[string]string{{"text": "orb"}},
			}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer server.Close()
	adapter, err := New(Config{ID: "remote:research", CardURL: server.URL, PollInterval: 10 * time.Millisecond})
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
		out, err := adapter.Submit(ctx, gateway.Work{Owner: "owner", TaskID: "t", Instruction: "find"})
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
			if event.Kind == gateway.EvInput {
				request, session = event.RequestID, event.SessionID
			}
		case <-deadline:
			t.Fatal("input was not requested")
		}
	}
	if err := adapter.RespondInput(ctx, session, request, "orb"); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if out.Text != "orb" || out.StopReason != "end_turn" {
			t.Fatalf("outcome = %+v", out)
		}
	case err := <-fail:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
