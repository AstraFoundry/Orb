package llm_test

import (
	"context"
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
