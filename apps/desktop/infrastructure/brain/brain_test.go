package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/keychain"
)

func TestDecodeSSEAccumulatesToolCalls(t *testing.T) {
	var body strings.Builder
	write := func(delta map[string]any, finish any) {
		b, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"delta": delta, "finish_reason": finish}},
		})
		if err != nil {
			t.Fatal(err)
		}
		body.WriteString("data: ")
		body.Write(b)
		body.WriteString("\n\n")
	}
	write(map[string]any{"reasoning_content": "hidden"}, nil)
	write(map[string]any{"content": "Hi"}, nil)
	write(map[string]any{"tool_calls": []any{map[string]any{
		"index": 1, "id": "call_b", "type": "function",
		"function": map[string]any{"name": "later", "arguments": ""},
	}}}, nil)
	write(map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "id": "call_a", "type": "function",
		"function": map[string]any{"name": "echo", "arguments": ""},
	}}}, nil)
	write(map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "function": map[string]any{"arguments": `{"text":"po`},
	}}}, nil)
	write(map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "function": map[string]any{"arguments": `ng"}`},
	}}}, nil)
	write(map[string]any{}, "tool_calls")
	body.WriteString(": keep-alive\n\n")
	body.WriteString("data: [DONE]\n\n")

	var got []application.BrainDelta
	err := decodeSSE(strings.NewReader(body.String()), &streamState{}, func(d application.BrainDelta) bool {
		got = append(got, d)
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("deltas = %#v", got)
	}
	if got[0].Text != "Hi" || got[0].Done {
		t.Fatalf("text delta = %#v", got[0])
	}
	if len(got[1].ToolCalls) != 2 {
		t.Fatalf("tools = %#v", got[1].ToolCalls)
	}
	if got[1].ToolCalls[0].Name != "echo" || got[1].ToolCalls[0].ID != "call_a" || got[1].ToolCalls[0].Arguments != `{"text":"pong"}` {
		t.Fatalf("first tool = %#v", got[1].ToolCalls[0])
	}
	if got[1].ToolCalls[1].Name != "later" || got[1].ToolCalls[1].ID != "call_b" {
		t.Fatalf("second tool = %#v", got[1].ToolCalls[1])
	}
	if !got[2].Done || got[2].Err != nil {
		t.Fatalf("done = %#v", got[2])
	}
	for _, d := range got {
		if strings.Contains(d.Text, "hidden") {
			t.Fatal("reasoning was spoken")
		}
	}
}

func TestStreamRequestShape(t *testing.T) {
	const key = "super-secret-key-value"
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	var seen map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &seen); err != nil {
			t.Errorf("body: %v", err)
		}
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()

	c := New(Config{
		Provider: application.BrainDeepSeek,
		APIKey:   key,
		BaseURL:  srv.URL,
		HTTP:     srv.Client(),
		Log:      logger,
	})
	ch, err := c.Stream(context.Background(), []application.ChatMessage{
		{Role: "system", Content: "be brief"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "", ToolCalls: []application.ToolCall{{ID: "call_1", Name: "echo", Arguments: `{"text":"x"}`}}},
		{Role: "tool", Content: "x", ToolCallID: "call_1"},
	}, []application.ToolSpec{{
		Name:        "echo",
		Description: "Echo",
		Parameters:  map[string]any{"type": "object"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var text string
	for d := range ch {
		if d.Err != nil {
			t.Fatal(d.Err)
		}
		text += d.Text
	}
	if text != "ok" {
		t.Fatalf("text = %q", text)
	}
	if auth != "Bearer "+key {
		t.Fatalf("auth = %q", auth)
	}
	if seen["model"] != "deepseek-flash" || seen["stream"] != true {
		t.Fatalf("payload = %#v", seen)
	}
	thinking, _ := seen["thinking"].(map[string]any)
	if thinking["type"] != "disabled" {
		t.Fatalf("thinking = %#v", seen["thinking"])
	}
	if strings.Contains(logBuf.String(), key) {
		t.Fatalf("log leaked the key: %s", logBuf.String())
	}
	msgs, _ := seen["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages = %#v", msgs)
	}
}

func TestGenericProviderOmitsThinking(t *testing.T) {
	var seen map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &seen)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	secrets := mapSecrets{keychain.Service + "\x00" + keychain.OpenAIAccount: "generic-secret-value"}
	c := New(Config{
		Provider: application.BrainOpenAICompatible,
		Model:    "gpt-test",
		BaseURL:  srv.URL + "/v1",
		Secrets:  secrets,
		HTTP:     srv.Client(),
	})
	if err := c.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := seen["thinking"]; ok {
		t.Fatalf("generic provider sent thinking: %#v", seen["thinking"])
	}
	if seen["model"] != "gpt-test" || seen["max_tokens"] != float64(1) || seen["stream"] != false {
		t.Fatalf("warm payload = %#v", seen)
	}
	if !strings.HasSuffix(srv.URL+"/v1/chat/completions", "/v1/chat/completions") {
		t.Fatal(srv.URL)
	}
}

func TestKeyFromKeychainAndBaseURL(t *testing.T) {
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	secrets := mapSecrets{
		keychain.Service + "\x00" + keychain.OpenAIAccount:     "generic-secret-value",
		keychain.Service + "\x00" + keychain.OpenAIBaseAccount: srv.URL + "/v1",
	}
	c := New(Config{
		Provider: application.BrainOpenAICompatible,
		Model:    "m",
		Secrets:  secrets,
		HTTP:     srv.Client(),
	})
	if err := c.Warm(context.Background()); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer generic-secret-value" {
		t.Fatalf("auth = %q", auth)
	}
}

func TestCheck(t *testing.T) {
	const key = "super-secret-key-value"
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"hi"}}]}`)
	}))
	defer okSrv.Close()
	c := New(Config{APIKey: key, BaseURL: okSrv.URL, HTTP: okSrv.Client()})
	d := c.Check(context.Background())
	if d.State != application.Ready || d.Progress != -1 || d.Detail != "DeepSeek · deepseek-flash" {
		t.Fatalf("ready = %#v", d)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, key)
	}))
	defer bad.Close()
	var logBuf bytes.Buffer
	c = New(Config{
		APIKey:  key,
		BaseURL: bad.URL,
		HTTP:    bad.Client(),
		Log:     slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	d = c.Check(context.Background())
	if d.State != application.Unavailable || strings.Contains(d.Detail, key) || strings.Contains(logBuf.String(), key) {
		t.Fatalf("detail = %q log = %s", d.Detail, logBuf.String())
	}
	_, err := c.Stream(context.Background(), []application.ChatMessage{{Role: "user", Content: "hi"}}, nil)
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("err = %v", err)
	}

	missing := New(Config{Provider: application.BrainDeepSeek})
	d = missing.Check(context.Background())
	if d.State != application.Unavailable || !strings.Contains(d.Detail, "keychain") {
		t.Fatalf("missing = %#v", d)
	}
}

func TestCancelAbortsStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := New(Config{APIKey: "super-secret-key-value", BaseURL: srv.URL, HTTP: srv.Client()})
	ctx, cancel := context.WithCancel(context.Background())
	ch, err := c.Stream(ctx, []application.ChatMessage{{Role: "user", Content: "hi"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case d, ok := <-ch:
			if !ok {
				return
			}
			if d.Err != nil && !errors.Is(d.Err, context.Canceled) {
				t.Fatal(d.Err)
			}
		case <-timer.C:
			t.Fatal("stream did not stop after cancel")
		}
	}
}

func TestEndpointJoin(t *testing.T) {
	if got := endpoint("https://api.deepseek.com"); got != "https://api.deepseek.com/chat/completions" {
		t.Fatal(got)
	}
	if got := endpoint("https://api.openai.com/v1/chat/completions"); got != "https://api.openai.com/v1/chat/completions" {
		t.Fatal(got)
	}
}

func TestHTTP2Transport(t *testing.T) {
	tr, ok := newClient().Transport.(*http.Transport)
	if !ok || !tr.ForceAttemptHTTP2 {
		t.Fatal("expected an HTTP/2 transport")
	}
}

func TestToolChoice(t *testing.T) {
	var seen map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &seen)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	c := New(Config{
		APIKey:     "super-secret-key-value",
		BaseURL:    srv.URL,
		HTTP:       srv.Client(),
		ToolChoice: "echo",
	})
	ch, err := c.Stream(context.Background(), []application.ChatMessage{{Role: "user", Content: "hi"}}, []application.ToolSpec{{Name: "echo"}})
	if err != nil {
		t.Fatal(err)
	}
	for range ch {
	}
	choice, _ := seen["tool_choice"].(map[string]any)
	fn, _ := choice["function"].(map[string]any)
	if fn["name"] != "echo" {
		t.Fatalf("tool_choice = %#v", seen["tool_choice"])
	}
}

type mapSecrets map[string]string

func (m mapSecrets) Read(ctx context.Context, service, account string) (string, error) {
	v, ok := m[service+"\x00"+account]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}

var _ application.Brain = (*Client)(nil)
