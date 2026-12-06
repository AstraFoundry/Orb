package llm_test

import (
	"context"
	"errors"
	"testing"

	"orb.local/core/llm"
)

type model struct{ name string }

func (*model) Stream(context.Context, llm.Request) (<-chan llm.Delta, error) {
	return nil, errors.New("unexpected model call")
}

func TestRegistryStableProfileResolution(t *testing.T) {
	profiles := []llm.Profile{{ID: "local", Model: "qwen", Kind: llm.OpenAICompatible}, {ID: "remote", Model: "claude", Kind: llm.Anthropic}}
	factory := func(profile llm.Profile) (llm.Model, error) { return &model{name: profile.Model}, nil }
	r, err := llm.NewRegistry(profiles, map[llm.Kind]llm.Factory{llm.OpenAICompatible: factory, llm.Anthropic: factory})
	if err != nil {
		t.Fatal(err)
	}
	profiles[0].ID = "wrote over input"
	result := r.Profiles()
	if result[0].ID != "local" || result[1].ID != "remote" {
		t.Fatalf("profiles %v", result)
	}
	result[0].Model = "wrote over output"
	first, err := r.Model("local")
	if err != nil || first.(*model).name != "qwen" {
		t.Fatalf("model resolution: %v, %v", first, err)
	}
	again, _ := r.Model("local")
	if again != first || r.Profiles()[0].Model != "qwen" {
		t.Fatal("registry failed to hold a stable model and profile")
	}
	if _, err := r.Model("unknown"); err == nil {
		t.Fatal("expected unknown profile error")
	}
}

func TestRegistryRejectsInvalidConfiguration(t *testing.T) {
	valid := llm.Profile{ID: "configured", Model: "test", Kind: llm.Gemini}
	failure := errors.New("factory failed")
	factories := map[llm.Kind]llm.Factory{
		llm.Gemini:           func(llm.Profile) (llm.Model, error) { return &model{}, nil },
		llm.Anthropic:        func(llm.Profile) (llm.Model, error) { return nil, failure },
		llm.OpenAICompatible: func(llm.Profile) (llm.Model, error) { return nil, nil },
	}
	for name, profiles := range map[string][]llm.Profile{
		"blank": {{Kind: llm.Gemini}}, "duplicate": {valid, valid},
		"unknown": {{ID: "unknown", Model: "test", Kind: "unknown"}},
		"nil":     {{ID: "nil", Model: "test", Kind: llm.OpenAICompatible}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := llm.NewRegistry(profiles, factories); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	_, err := llm.NewRegistry([]llm.Profile{{ID: "failing", Model: "test", Kind: llm.Anthropic}}, factories)
	if !errors.Is(err, failure) {
		t.Fatalf("wrapped error = %v", err)
	}
}
