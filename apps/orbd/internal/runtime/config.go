package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

func modelRegistry(ctx context.Context, dir string, settings application.Settings, keys *keychain.Store) (llm.Registry, llm.Model, error) {
	profiles, err := readProfiles(ctx, dir, settings, keys)
	if err != nil {
		return nil, nil, err
	}
	registry, err := models.NewRegistry(profiles, keys, nil)
	if err != nil {
		return nil, nil, err
	}
	id := settings.BrainProfile
	if id == "" && len(profiles) != 0 {
		id = profiles[0].ID
	}
	model, err := registry.Model(id)
	return registry, model, err
}

func readProfiles(ctx context.Context, dir string, settings application.Settings, keys *keychain.Store) ([]llm.Profile, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "models.json"))
	if errors.Is(err, os.ErrNotExist) {
		profile, err := defaultProfile(ctx, settings, keys)
		return []llm.Profile{profile}, err
	}
	if err != nil {
		return nil, fmt.Errorf("read model profiles: %w", err)
	}
	var profiles []llm.Profile
	if err := json.Unmarshal(raw, &profiles); err != nil {
		return nil, fmt.Errorf("decode model profiles: %w", err)
	}
	return profiles, nil
}

func defaultProfile(ctx context.Context, settings application.Settings, keys *keychain.Store) (llm.Profile, error) {
	profile := llm.Profile{ID: "default", Kind: llm.OpenAICompatible, Model: settings.BrainModel, BaseURL: settings.BrainBaseURL}
	switch settings.Brain {
	case application.BrainLocal:
		if profile.BaseURL == "" {
			profile.BaseURL = "http://127.0.0.1:8080/v1"
		}
		if profile.Model == "" {
			profile.Model = "local"
		}
	case application.BrainOpenAICompatible:
		if profile.Model == "" {
			profile.Model = "gpt-4o-mini"
		}
		if profile.BaseURL == "" {
			base, err := keys.Lookup(ctx, keychain.OpenAIBaseAccount)
			if err != nil {
				return llm.Profile{}, fmt.Errorf("read brain endpoint: %w", err)
			}
			profile.BaseURL = base
		}
		profile.KeyRef = keychain.OpenAIAccount
	default:
		if profile.BaseURL == "" {
			profile.BaseURL = "https://api.deepseek.com"
			profile.KeyRef = keychain.DeepSeekKeyRef
		}
		if profile.Model == "" {
			profile.Model = "deepseek-flash"
		}
	}
	return profile, nil
}
