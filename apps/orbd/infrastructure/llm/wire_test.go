package llm_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"orb.local/core/llm"
	models "orb.local/orbd/infrastructure/llm"
)

func TestResponsesStreamAndToolCall(t *testing.T) {
	const secret = "test-credential"
	var sawPath, sawAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawPath = r.URL.Path
		sawAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte(sse(
			`{"type":"response.output_text.delta","delta":"Hello "}`,
			`{"type":"response.output_text.delta","delta":"there"}`,
			`{"type":"response.output_item.added","item":{"type":"function_call","id":"fc_1","call_id":"call-a","name":"lookup"}}`,
			`{"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"{\"city\":\"Paris\"}"}`,
			`{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"call-a","name":"lookup"}}`,
			`{"type":"response.completed","response":{"id":"resp","status":"completed"}}`,
		)))
	}))
	defer server.Close()
	registry, err := models.NewRegistry([]llm.Profile{{
		ID: "fixture", Kind: llm.OpenAICompatible, Model: "gpt-6-luna", BaseURL: server.URL, KeyRef: "brain/openai",
	}}, secrets(func(context.Context, string) (string, error) { return secret, nil }), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	model, err := registry.Model("fixture")
	if err != nil {
		t.Fatal(err)
	}
	got := collect(t, context.Background(), model, llm.Request{
		Messages:  []llm.Message{{Role: "user", Content: "Look up Paris"}},
		Tools:     []llm.Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}},
		MaxTokens: 32,
	})
	if sawPath != "/responses" || sawAuth != "Bearer "+secret {
		t.Fatalf("path %s auth %s", sawPath, sawAuth)
	}
	if got.Content != "Hello there" || len(got.ToolCalls) != 1 || got.ToolCalls[0].ID != "call-a" ||
		got.ToolCalls[0].Name != "lookup" || got.ToolCalls[0].Arguments != `{"city":"Paris"}` {
		t.Fatalf("%+v", got)
	}
}

func TestModelDoesNotFollowRedirects(t *testing.T) {
	const secret = "test-credential"
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	registry, err := models.NewRegistry([]llm.Profile{{
		ID: "fixture", Kind: llm.OpenAICompatible, Model: "local", BaseURL: server.URL, KeyRef: "brain/openai-compatible",
	}}, secrets(func(context.Context, string) (string, error) { return secret, nil }), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	model, _ := registry.Model("fixture")
	out, err := model.Stream(context.Background(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		if strings.Contains(err.Error(), secret) || followed.Load() {
			t.Fatal(err)
		}
		return
	}
	for delta := range out {
		if delta.Err != nil && strings.Contains(delta.Err.Error(), secret) {
			t.Fatal(delta.Err)
		}
	}
	if followed.Load() {
		t.Fatal("redirect was followed")
	}
}

// The proxy sees an explicit effort only when its profile opts in.
// A small completion budget remains a hard limit for the caller.
func TestChatEffortOnLocalWire(t *testing.T) {
	for _, tc := range []struct {
		name         string
		send, reason bool
		want         string
	}{
		{"server default", false, false, ""},
		{"disabled", true, false, "none"},
		{"enabled", true, true, "high"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Effort string `json:"reasoning_effort"`
					Budget int    `json:"max_tokens"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Effort != tc.want || body.Budget != 96 || r.Header.Get("Authorization") != "" || r.URL.Path != "/proxy/v1/chat/completions" {
					t.Errorf("unexpected local request: %+v %v", body, err)
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte(sse(`{"choices":[{"index":0,"delta":{"content":"Done"},"finish_reason":"stop"}]}`, "[DONE]")))
			}))
			defer server.Close()
			p := llm.Profile{ID: "local", Kind: llm.OpenAICompatible, BaseURL: server.URL + "/proxy/v1", Model: "example", SendReasoningEffort: tc.send, Reasoning: tc.reason}
			reg, err := models.NewRegistry([]llm.Profile{p}, nil, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			m, err := reg.Model(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			stream, err := m.Stream(t.Context(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "test"}}, MaxTokens: 96})
			if err != nil {
				t.Fatal(err)
			}
			done := false
			for d := range stream {
				if d.Err != nil {
					t.Fatal(d.Err)
				}
				done = done || d.Done
			}
			if !done {
				t.Fatal("no completion")
			}
		})
	}
}

func TestChatSeparatesSplitEnvelopesFromOutputAndReplay(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		fail       bool
	}{
		{"metadata", "<think:abc12>private</think:abc12>ok", false},
		{"empty", "<think></think>ok", false},
		{"truncated", "<think:abc>private", true},
		{"mismatch", "<think:abc>private</think:def>ok", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				for _, c := range tc.text {
					data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]string{"content": string(c)}}}})
					w.Write([]byte(sse(string(data))))
				}
				w.Write([]byte(sse(`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, "[DONE]")))
			}))
			defer srv.Close()
			p := llm.Profile{ID: "local", Kind: llm.OpenAICompatible, BaseURL: srv.URL, Model: "example"}
			reg, err := models.NewRegistry([]llm.Profile{p}, nil, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			m, err := reg.Model(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			stream, err := m.Stream(t.Context(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "Hello"}}})
			if err != nil {
				t.Fatal(err)
			}
			var public string
			var failed, done bool
			for d := range stream {
				if strings.Contains(string(d.ProviderState), "private") || strings.Contains(string(d.ProviderState), "think:") {
					t.Fatal("metadata persisted")
				}
				public += d.Text
				failed = failed || d.Err != nil
				done = done || d.Done
			}
			if failed != tc.fail || done == tc.fail || tc.fail && public != "" || !tc.fail && public != "ok" {
				t.Fatal("invalid delivery", len(public), failed, done)
			}
		})
	}
}
