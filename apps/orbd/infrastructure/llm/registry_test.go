package llm_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"orb.local/core/llm"
	models "orb.local/orbd/infrastructure/llm"
)

type secrets func(context.Context, string) (string, error)

func (s secrets) Lookup(ctx context.Context, ref string) (string, error) { return s(ctx, ref) }

type fixture struct {
	kind                                           llm.Kind
	model, endpoint, header, secret, first, second string
	initial, continuation                          []string
}

func TestProviderToolRoundTrips(t *testing.T) {
	for _, f := range []fixture{
		{
			kind: llm.OpenAICompatible, model: "local-model", endpoint: "/chat/completions", header: "Authorization", secret: "Bearer test-credential",
			first: sse(
				`{"choices":[{"delta":{"reasoning_content":"hidden ","content":"Working. "}}]}`,
				`{"choices":[{"delta":{"reasoning_content":"thought","tool_calls":[{"index":1,"id":"call-b","function":{"name":"lookup","arguments":"{}"}},{"index":0,"id":"call-a","function":{"name":"lookup","arguments":"{\"ci"}}]}}]}`,
				`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ty\":\"Paris\"}"}}]},"finish_reason":"tool_calls"}]}`,
			),
			second:       sse(`{"choices":[{"delta":{"content":"Final answer"},"finish_reason":"stop"}]}`),
			initial:      []string{`"stream":true`, `"max_tokens":4096`, `data:image/png;base64,`, `"type":"function"`},
			continuation: []string{`"reasoning_content":"hidden thought"`, `"tool_call_id":"call-a"`, `"tool_call_id":"call-b"`},
		},
		{
			kind: llm.Anthropic, model: "claude-opus-4-6", endpoint: "/v1/messages", header: "x-api-key", secret: "test-credential",
			first: sse(
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hidden thought"}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"fake-signature"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"Working. "}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"call-a","name":"lookup","input":{}}}`,
				`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"city\""}}`,
				`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":":\"Paris\"}"}}`,
				`{"type":"content_block_stop","index":2}`,
				`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"call-b","name":"lookup","input":{}}}`,
				`{"type":"content_block_stop","index":3}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
				`{"type":"message_stop"}`,
			),
			second: sse(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"Final answer"}}`,
				`{"type":"content_block_stop","index":0}`, `{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`, `{"type":"message_stop"}`),
			initial:      []string{`"system":"Stay brief"`, `"type":"adaptive"`, `"media_type":"image/png"`, `"input_schema"`},
			continuation: []string{`"signature":"fake-signature"`, `"thinking":"hidden thought"`, `"tool_use_id":"call-a"`, `"tool_use_id":"call-b"`},
		},
		{
			kind: llm.Gemini, model: "gemini-3-test", endpoint: "/v1beta/models/gemini-3-test:streamGenerateContent?alt=sse",
			header: "x-goog-api-key", secret: "test-credential",
			first: sse(
				`{"candidates":[{"content":{"parts":[{"thought":true,"text":"hidden thought"},{"text":"Working. "}]}}]}`,
				`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"lookup","args":{"city":"Paris"}},"thoughtSignature":"fake-signature"},{"functionCall":{"id":"native-b","name":"lookup","args":{}}}]}}]}`,
				`{"candidates":[{"finishReason":"STOP"}]}`,
			),
			second:       sse(`{"candidates":[{"content":{"parts":[{"text":"Final answer"}]},"finishReason":"STOP"}]}`),
			initial:      []string{`"systemInstruction"`, `"thinkingLevel":"high"`, `"mimeType":"image/png"`, `"parametersJsonSchema"`},
			continuation: []string{`"thoughtSignature":"fake-signature"`, `"thought":true`, `"functionResponse"`, `"id":"native-b"`},
		},
	} {
		t.Run(string(f.kind), func(t *testing.T) { testRoundTrip(t, f) })
	}
}

func testRoundTrip(t *testing.T, f fixture) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type seen struct{ body string }
	requests := make(chan seen, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != f.endpoint || r.Header.Get(f.header) != f.secret {
			t.Error("unexpected model URL or authentication header")
		}
		if f.kind == llm.Anthropic && r.Header.Get("anthropic-version") != "2023-06-01" {
			t.Error("missing the Claude API version")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		body := string(raw)
		requests <- seen{body}
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(body, "fixture result") {
			fmt.Fprint(w, f.second)
		} else {
			fmt.Fprint(w, f.first)
		}
	}))
	defer server.Close()
	keySource := secrets(func(_ context.Context, ref string) (string, error) {
		if ref != "brain/fake" {
			t.Error("credential lookup used the wrong key reference")
		}
		return "test-credential", nil
	})
	registry, err := models.NewRegistry([]llm.Profile{{
		ID: "fixture", Kind: f.kind, Model: f.model, BaseURL: server.URL, KeyRef: "brain/fake", Reasoning: true,
	}}, keySource, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	model, err := registry.Model("fixture")
	if err != nil {
		t.Fatal(err)
	}
	req := llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: "Stay brief"},
			{Role: "user", Content: "Compare locations", Images: [][]byte{{137, 80, 78, 71, 13, 10, 26, 10}}},
		},
		Tools: []llm.Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}}, MaxTokens: 4096,
	}
	assistant := collect(t, ctx, model, req)
	body := (<-requests).body
	for _, want := range f.initial {
		if !strings.Contains(body, want) {
			t.Errorf("request lacked %s", want)
		}
	}
	if assistant.Content != "Working. " || len(assistant.ToolCalls) != 2 || len(assistant.ProviderState) == 0 ||
		assistant.ToolCalls[0].Arguments != `{"city":"Paris"}` || assistant.ToolCalls[0].ID == assistant.ToolCalls[1].ID {
		t.Fatalf("invalid assistant tool turn: %+v", assistant)
	}
	req.Messages = append(req.Messages, assistant)
	for _, call := range assistant.ToolCalls {
		req.Messages = append(req.Messages, llm.Message{Role: "tool", ToolCallID: call.ID, Content: "fixture result"})
	}
	final := collect(t, ctx, model, req)
	body = (<-requests).body
	for _, want := range f.continuation {
		if !strings.Contains(body, want) {
			t.Errorf("tool continuation lacked %s", want)
		}
	}
	if strings.Contains(body, "gemini-call-1") || strings.Contains(body, "test-credential") {
		t.Error("request body leaked synthetic call ID or credential")
	}
	if final.Content != "Final answer" || len(final.ToolCalls) != 0 {
		t.Fatalf("invalid final message: %+v", final)
	}
	if f.kind == llm.Anthropic || f.kind == llm.Gemini {
		var payload struct {
			Messages []map[string]json.RawMessage `json:"messages"`
			Contents []map[string]json.RawMessage `json:"contents"`
		}
		if err := json.Unmarshal([]byte(body), &payload); err != nil || len(payload.Messages)+len(payload.Contents) != 3 {
			t.Errorf("parallel tool results should share a single user message: %v", err)
		}
	}
}

func sse(events ...string) string { return "data: " + strings.Join(events, "\n\ndata: ") + "\n\n" }

func collect(t *testing.T, ctx context.Context, model llm.Model, req llm.Request) llm.Message {
	t.Helper()
	out, err := model.Stream(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	message := llm.Message{Role: "assistant"}
	done := false
	for delta := range out {
		if delta.Err != nil || done {
			t.Fatalf("unexpected stream delta: %+v", delta)
		}
		message.Content += delta.Text
		message.ToolCalls = append(message.ToolCalls, delta.ToolCalls...)
		if delta.ProviderState != nil {
			message.ProviderState = delta.ProviderState
		}
		done = delta.Done
	}
	if !done {
		t.Fatal("model response was never completed")
	}
	return message
}

func TestTruncatedModelStreamsFailBeforeDispatch(t *testing.T) {
	for _, f := range []fixture{
		{kind: llm.OpenAICompatible, first: sse(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"tool","arguments":"{}"}}]}}]}`, "[DONE]")},
		{kind: llm.Anthropic, first: sse(`{"type":"content_block_start","content_block":{"type":"tool_use","id":"a","name":"tool","input":{}}}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`, `{"type":"message_stop"}`)},
		{kind: llm.Gemini, first: sse(`{"candidates":[{"content":{"parts":[{"functionCall":{"name":"tool","args":{}}}]}}]}`)},
	} {
		t.Run(string(f.kind), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, f.first) }))
			defer server.Close()
			registry, err := models.NewRegistry([]llm.Profile{{ID: "fixture", Kind: f.kind, Model: "test", BaseURL: server.URL}}, nil, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			model, _ := registry.Model("fixture")
			out, err := model.Stream(context.Background(), llm.Request{Messages: []llm.Message{{Role: "user", Content: "hello"}}})
			if err != nil {
				t.Fatal(err)
			}
			failed := false
			for delta := range out {
				if delta.Done || len(delta.ToolCalls) != 0 {
					t.Fatalf("incomplete stream produced a terminal result: %+v", delta)
				}
				failed = failed || delta.Err != nil
			}
			if !failed {
				t.Fatal("truncated stream closed without an error")
			}
		})
	}
}
