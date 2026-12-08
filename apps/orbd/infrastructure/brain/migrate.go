package brain

import (
	"context"
	"strings"

	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
)

// Migrate copies a shared DeepSeek key into Orb's own item when Orb has no
// language model yet, and rewrites profiles that still name the old reference.
// The shared item is looked up by service only. The key is never logged.
func (s *Service) Migrate(ctx context.Context) ([]llm.Profile, error) {
	profiles, err := ReadProfiles(s.Dir)
	if err != nil {
		return nil, err
	}
	changed := false
	for i := range profiles {
		if profiles[i].KeyRef != keychain.DeepSeekKeyRef {
			continue
		}
		if err := s.copySharedDeepSeek(ctx); err != nil {
			return nil, err
		}
		profiles[i].KeyRef = "brain/deepseek"
		changed = true
	}
	if changed {
		if err := WriteProfiles(s.Dir, profiles); err != nil {
			return nil, err
		}
	}
	if len(profiles) > 0 {
		return profiles, nil
	}
	restored := s.profilesFromKeys(ctx)
	if len(restored) > 0 {
		if err := WriteProfiles(s.Dir, restored); err != nil {
			return nil, err
		}
		return restored, nil
	}
	if s.anyOrbKey(ctx) {
		return nil, nil
	}
	secret, err := s.Keys.ReadService(ctx, keychain.DeepSeekService)
	if err != nil {
		return nil, nil
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, nil
	}
	if err := s.Keys.Write(ctx, "brain/deepseek", secret); err != nil {
		return nil, err
	}
	if s.Log != nil {
		s.Log.Info("migrated shared deepseek key", "account", "brain/deepseek")
	}
	profile, err := ProfileFor("deepseek", "", "")
	if err != nil {
		return nil, err
	}
	profiles = []llm.Profile{profile}
	if err := WriteProfiles(s.Dir, profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

func (s *Service) copySharedDeepSeek(ctx context.Context) error {
	ok, err := s.Keys.Exists(ctx, keychain.Service, "brain/deepseek")
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	secret, err := s.Keys.ReadService(ctx, keychain.DeepSeekService)
	if err != nil {
		return nil
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil
	}
	if err := s.Keys.Write(ctx, "brain/deepseek", secret); err != nil {
		return err
	}
	if s.Log != nil {
		s.Log.Info("migrated shared deepseek key", "account", "brain/deepseek")
	}
	return nil
}

// profilesFromKeys rebuilds profiles for keys Orb already holds, without
// reading the secrets.
func (s *Service) profilesFromKeys(ctx context.Context) []llm.Profile {
	var out []llm.Profile
	for _, spec := range providers {
		if spec.Local {
			continue
		}
		ok, err := s.Keys.Exists(ctx, keychain.Service, "brain/"+spec.ID)
		if err != nil || !ok {
			continue
		}
		profile, err := ProfileFor(spec.ID, "", "")
		if err != nil {
			continue
		}
		out = append(out, profile)
	}
	return out
}

func (s *Service) anyOrbKey(ctx context.Context) bool {
	for _, spec := range providers {
		ok, err := s.Keys.Exists(ctx, keychain.Service, "brain/"+spec.ID)
		if err == nil && ok {
			return true
		}
	}
	return false
}
