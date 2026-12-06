package llm

import (
	"fmt"
	"strings"
)

// Factory builds a model without performing network or credential I/O.
type Factory func(Profile) (Model, error)

type registry struct {
	profiles []Profile
	models   map[string]Model
}

// NewRegistry resolves configured profiles once and shares each model across
// callers. It preserves profile order and does not choose an implicit default.
func NewRegistry(profiles []Profile, factories map[Kind]Factory) (Registry, error) {
	r := &registry{models: make(map[string]Model, len(profiles))}
	for _, profile := range profiles {
		if profile.ID == "" || strings.TrimSpace(profile.ID) != profile.ID || strings.TrimSpace(profile.Model) == "" {
			return nil, fmt.Errorf("model profile requires an ID and model")
		}
		if _, exists := r.models[profile.ID]; exists {
			return nil, fmt.Errorf("duplicate model profile %q", profile.ID)
		}
		factory := factories[profile.Kind]
		if factory == nil {
			return nil, fmt.Errorf("unsupported provider kind for model profile %q", profile.ID)
		}
		model, err := factory(profile)
		if err != nil {
			return nil, fmt.Errorf("configure model profile %q: %w", profile.ID, err)
		}
		if model == nil {
			return nil, fmt.Errorf("model factory returned no model for profile %q", profile.ID)
		}
		r.models[profile.ID] = model
		r.profiles = append(r.profiles, profile)
	}
	return r, nil
}

func (r *registry) Profiles() []Profile {
	return append([]Profile(nil), r.profiles...)
}

func (r *registry) Model(profileID string) (Model, error) {
	model, ok := r.models[profileID]
	if !ok {
		return nil, fmt.Errorf("model profile %q is unavailable", profileID)
	}
	return model, nil
}
