package runtime

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/orbd/infrastructure/brain"
	"orb.local/orbd/infrastructure/keychain"
	models "orb.local/orbd/infrastructure/llm"
)

// modelSlot is the language model the engine is using. Connect replaces it
// without restarting the process; callers keep this pointer.
type modelSlot struct {
	mu       sync.RWMutex
	reg      llm.Registry
	model    llm.Model
	active   llm.Profile
	ready    bool
	language func() application.Language
}

func (s *modelSlot) install(profiles []llm.Profile, active string, keys *keychain.Store, client *http.Client) error {
	reg, err := models.NewRegistry(profiles, keys, client)
	if err != nil {
		return err
	}
	active = chooseProfile(profiles, active)
	var model llm.Model
	var prof llm.Profile
	if active != "" {
		model, err = reg.Model(active)
		if err != nil {
			return err
		}
		for _, p := range profiles {
			if p.ID == active {
				prof = p
				break
			}
		}
	}
	s.mu.Lock()
	s.reg = reg
	s.model = model
	s.active = prof
	s.ready = model != nil
	s.mu.Unlock()
	return nil
}

func chooseProfile(profiles []llm.Profile, want string) string {
	if want != "" {
		for _, p := range profiles {
			if p.ID == want {
				return want
			}
		}
	}
	if len(profiles) == 0 {
		return ""
	}
	return profiles[0].ID
}

func (s *modelSlot) Stream(ctx context.Context, req llm.Request) (<-chan llm.Delta, error) {
	s.mu.RLock()
	model := s.model
	s.mu.RUnlock()
	if model == nil {
		return nil, errors.New(application.Phrase(s.lang(), "No language model is connected.", "还没有连接语言模型。"))
	}
	return model.Stream(ctx, req)
}

func (s *modelSlot) Profiles() []llm.Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.reg == nil {
		return nil
	}
	return s.reg.Profiles()
}

func (s *modelSlot) Model(id string) (llm.Model, error) {
	s.mu.RLock()
	reg := s.reg
	s.mu.RUnlock()
	if reg == nil {
		return nil, errors.New(application.Phrase(s.lang(), "No language model is connected.", "还没有连接语言模型。"))
	}
	return reg.Model(id)
}

func (s *modelSlot) Health() application.Dependency {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return application.Dependency{State: application.NotReady, Progress: -1}
	}
	return application.Dependency{State: application.Ready, Detail: brain.Detail(s.active), Progress: -1}
}

func (s *modelSlot) lang() application.Language {
	if s == nil || s.language == nil {
		return application.English
	}
	if s.language() == application.SimplifiedChinese {
		return application.SimplifiedChinese
	}
	return application.English
}

func brainDependency(slot *modelSlot) application.Dependency {
	if slot == nil {
		return application.Dependency{State: application.NotReady, Progress: -1}
	}
	return slot.Health()
}
