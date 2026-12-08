package runtime

import (
	"context"
	"fmt"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/brain"
	"orb.local/orbd/infrastructure/keychain"
)

// legacyProfiles keeps a brain the user configured before models.json:
// a local server, or an OpenAI-compatible endpoint. The default DeepSeek
// settings are not a configured brain; that key is migrated separately.
func legacyProfiles(ctx context.Context, settings application.Settings, keys *keychain.Store) ([]llm.Profile, error) {
	switch settings.Brain {
	case application.BrainLocal:
		base := settings.BrainBaseURL
		if base == "" {
			base = "http://127.0.0.1:8080/v1"
		}
		profile, err := brain.ProfileFor("local", settings.BrainModel, base)
		if err != nil {
			return nil, err
		}
		return []llm.Profile{profile}, nil
	case application.BrainOpenAICompatible:
		base := settings.BrainBaseURL
		if base == "" {
			saved, err := keys.Lookup(ctx, keychain.OpenAIBaseAccount)
			if err != nil {
				return nil, fmt.Errorf("read brain endpoint: %w", err)
			}
			base = saved
		}
		profile, err := brain.ProfileFor("openai-compatible", settings.BrainModel, base)
		if err != nil {
			return nil, err
		}
		return []llm.Profile{profile}, nil
	default:
		return nil, nil
	}
}

func applyBrainSettings(s *application.Settings, profile llm.Profile) {
	s.BrainProfile = profile.ID
	s.BrainModel = profile.Model
	s.BrainBaseURL = profile.BaseURL
	switch brain.ProviderOf(profile) {
	case "deepseek":
		s.Brain = application.BrainDeepSeek
	case "local":
		s.Brain = application.BrainLocal
	case "openai-compatible":
		s.Brain = application.BrainOpenAICompatible
	}
}
