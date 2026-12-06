// Package llm assembles the daemon's model registry from configured profiles.
// Each adapter owns its wire protocol, and secrets are read on demand.
package llm

import (
	"net/http"

	core "orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/llm/anthropic"
	"orb.local/orbd/infrastructure/llm/gemini"
	"orb.local/orbd/infrastructure/llm/internal/wire"
	"orb.local/orbd/infrastructure/llm/openai"
)

type Secrets = wire.Secrets

// NewRegistry builds the models selected by the daemon's profile configuration.
// A nil secret store uses the login keychain. Empty KeyRef allows local models
// that accept unauthenticated requests.
func NewRegistry(profiles []core.Profile, secrets Secrets, client *http.Client) (core.Registry, error) {
	if secrets == nil {
		secrets = &keychain.Store{}
	}
	return core.NewRegistry(profiles, map[core.Kind]core.Factory{
		core.OpenAICompatible: func(p core.Profile) (core.Model, error) { return openai.New(p, client, secrets) },
		core.Anthropic:        func(p core.Profile) (core.Model, error) { return anthropic.New(p, client, secrets) },
		core.Gemini:           func(p core.Profile) (core.Model, error) { return gemini.New(p, client, secrets) },
	})
}
