package brain

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"orb.local/core/llm"
	models "orb.local/orbd/infrastructure/llm"
)

func TestListFilterAndDefault(t *testing.T) {
	cases := []struct {
		provider, kind, body, path, query, header, def string
		drop                                           string
	}{
		{
			provider: "deepseek", kind: string(llm.OpenAICompatible),
			body: `{"data":[{"id":"deepseek-chat"},{"id":"deepseek-v4-flash"},{"id":"deepseek-v4-flash-20260301"},{"id":"deepseek-vl-vision"}]}`,
			path: "/models", header: "Authorization", def: "deepseek-v4-flash", drop: "deepseek-vl-vision",
		},
		{
			provider: "openai", kind: string(llm.OpenAICompatible),
			body: `{"data":[{"id":"gpt-5.6-luna"},{"id":"gpt-6-luna"},{"id":"gpt-6-luna-2026-11-01"},{"id":"gpt-6-mini"},{"id":"gpt-realtime"},{"id":"gpt-4o-audio-preview"},{"id":"text-embedding-3-small"},{"id":"gpt-image-1"}]}`,
			path: "/models", header: "Authorization", def: "gpt-6-luna", drop: "gpt-realtime",
		},
		{
			provider: "anthropic", kind: string(llm.Anthropic),
			body: `{"data":[{"id":"claude-sonnet-5-5","display_name":"Sonnet"},{"id":"claude-haiku-5","display_name":"Haiku"},{"id":"claude-haiku-4-5","display_name":"Haiku 4.5"},{"id":"claude-opus-5-preview","display_name":"Preview"}],"has_more":false}`,
			path: "/v1/models", query: "limit=1000", header: "x-api-key", def: "claude-haiku-5", drop: "claude-opus-5-preview",
		},
		{
			provider: "google", kind: string(llm.Gemini),
			body: `{"models":[{"name":"models/gemini-2.5-flash","displayName":"Flash"},{"name":"models/gemini-3.5-flash-lite","displayName":"Flash-Lite"},{"name":"models/gemini-2.5-flash-lite","displayName":"Flash-Lite 2.5"},{"name":"models/gemini-3-pro-preview","displayName":"Preview"},{"name":"models/gemini-embedding-001","displayName":"Embed"},{"name":"models/gemini-2.5-flash-image","displayName":"Image"}]}`,
			path: "/v1beta/models", query: "pageSize=1000", header: "x-goog-api-key", def: "gemini-3.5-flash-lite", drop: "gemini-embedding-001",
		},
		{
			provider: "openrouter", kind: string(llm.OpenAICompatible),
			body: `{"data":[{"id":"anthropic/claude-haiku-5"},{"id":"openai/gpt-6-luna"},{"id":"openai/gpt-5-mini"},{"id":"deepseek/deepseek-v4-flash"}]}`,
			path: "/models", header: "Authorization", def: "openai/gpt-6-luna",
		},
		{
			provider: "openai-compatible", kind: string(llm.OpenAICompatible),
			body: `{"data":[{"id":"gpt-6-luna"},{"id":"gpt-6-mini"},{"id":"whisper-1"}]}`,
			path: "/models", header: "Authorization", def: "gpt-6-luna",
		},
		{
			provider: "anthropic-compatible", kind: string(llm.Anthropic),
			body: `{"data":[{"id":"claude-haiku-5","display_name":"Haiku"},{"id":"claude-sonnet-5-5","display_name":"Sonnet"}],"has_more":false}`,
			path: "/v1/models", query: "limit=1000", header: "x-api-key", def: "claude-haiku-5",
		},
		{
			provider: "local", kind: string(llm.OpenAICompatible),
			body: `{"data":[{"id":"qwen3:8b"},{"id":"llama3.2"}]}`,
			path: "/models", def: "llama3.2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			const secret = "sk-list-fixture"
			var sawPath, sawQuery, sawHeader string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sawPath = r.URL.Path
				sawQuery = r.URL.RawQuery
				sawHeader = r.Header.Get(tc.header)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			key := secret
			if tc.provider == "local" {
				key = ""
			}
			ids, err := models.Catalog(context.Background(), llm.Profile{
				ID: tc.provider, Kind: llm.Kind(tc.kind), BaseURL: srv.URL, Model: "placeholder", KeyRef: "brain/" + tc.provider,
			}, key, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			listed := filterModels(ids)
			if tc.drop != "" && contains(listed, tc.drop) {
				t.Fatalf("kept %s in %+v", tc.drop, listed)
			}
			got, err := pick(tc.provider, "", listed)
			if err != nil || got != tc.def {
				t.Fatalf("default %q (%v), listed %+v", got, err, listed)
			}
			if sawPath != tc.path {
				t.Fatalf("path %s", sawPath)
			}
			if tc.query != "" && !strings.Contains(sawQuery, tc.query) {
				t.Fatalf("query %s", sawQuery)
			}
			if tc.provider == "local" {
				if sawHeader != "" {
					t.Fatalf("local sent %q", sawHeader)
				}
				return
			}
			want := secret
			if tc.header == "Authorization" {
				want = "Bearer " + secret
			}
			if sawHeader != want {
				t.Fatalf("header %q", sawHeader)
			}
		})
	}
}

func TestAliasBeatsDatedSnapshot(t *testing.T) {
	listed := filterModels([]string{"claude-haiku-4-5-20251001", "claude-haiku-4-5"})
	if got := DefaultModel("anthropic", listed); got != "claude-haiku-4-5" {
		t.Fatalf("%s from %+v", got, listed)
	}
}

func TestEmptyListKeepsTheStaticFallback(t *testing.T) {
	got, err := pick("local", "", nil)
	if err != nil || got != modelLocal {
		t.Fatalf("%q %v", got, err)
	}
}

func TestPickRejectsAnUnlistedName(t *testing.T) {
	_, err := pick("deepseek", "not-a-model", []string{"deepseek-v4-flash"})
	if err != errModel {
		t.Fatalf("%v", err)
	}
	got, err := pick("deepseek", "deepseek-chat", []string{"deepseek-v4-flash", "deepseek-chat"})
	if err != nil || got != "deepseek-chat" {
		t.Fatalf("%q %v", got, err)
	}
}

func contains(ids []string, want string) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}
