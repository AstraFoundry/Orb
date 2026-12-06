package llm_test

import (
	"context"
	"os"
	"testing"
	"time"

	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

func TestLiveProviderToolRoundTrip(t *testing.T) {
	if os.Getenv("ORB_IT") != "1" {
		t.Skip("set ORB_IT=1 to test configured model providers")
	}
	keys := &keychain.Store{}
	for _, profile := range []llm.Profile{
		{ID: "deepseek", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: keychain.DeepSeekKeyRef},
		{ID: "deepseek-thinking", Kind: llm.OpenAICompatible, BaseURL: "https://api.deepseek.com", Model: "deepseek-flash", KeyRef: keychain.DeepSeekKeyRef, Reasoning: true},
		{ID: "anthropic", Kind: llm.Anthropic, Model: os.Getenv("ORB_IT_ANTHROPIC_MODEL"), KeyRef: "brain/anthropic"},
		{ID: "gemini", Kind: llm.Gemini, Model: os.Getenv("ORB_IT_GEMINI_MODEL"), KeyRef: "brain/gemini"},
	} {
		t.Run(profile.ID, func(t *testing.T) {
			if profile.Model == "" {
				t.Skip("no live model selected for this provider")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			if key, err := keys.Lookup(ctx, profile.KeyRef); err != nil || key == "" {
				t.Skip("no login keychain credential for this profile")
			}
			registry, err := models.NewRegistry([]llm.Profile{profile}, keys, nil)
			if err != nil {
				t.Fatal(err)
			}
			model, err := registry.Model(profile.ID)
			if err != nil {
				t.Fatal(err)
			}
			req := llm.Request{
				Messages: []llm.Message{
					{Role: "system", Content: "For this test, call fixture_echo exactly once before answering. After the tool result, reply with its exact text."},
					{Role: "user", Content: "Run the test."},
				},
				Tools: []llm.Tool{{Name: "fixture_echo", Description: "Return the fixture text.", Parameters: map[string]any{
					"type": "object", "properties": map[string]any{"label": map[string]string{"type": "string"}},
					"required": []string{"label"},
				}}},
				MaxTokens: 1024,
			}
			assistant := collect(t, ctx, model, req)
			if len(assistant.ToolCalls) != 1 || assistant.ToolCalls[0].Name != "fixture_echo" {
				t.Fatal("live model did not return the requested function call")
			}
			req.Messages = append(req.Messages, assistant, llm.Message{
				Role: "tool", ToolCallID: assistant.ToolCalls[0].ID, Content: "fixture passed",
			})
			final := collect(t, ctx, model, req)
			if final.Content == "" || len(final.ToolCalls) != 0 {
				t.Fatal("live model did not complete after the tool result")
			}
		})
	}
}
