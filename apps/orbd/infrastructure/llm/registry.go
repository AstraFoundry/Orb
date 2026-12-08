// Package llm assembles the daemon's model registry from configured profiles.
// Every profile speaks through Republic. Secrets are read on demand from the
// keychain reference on the profile, never from the environment.
//
// The hand-written Chat Completions, Messages, and Gemini adapters were
// removed once this Republic adapter passed their httptest round-trips.
package llm

import (
	"context"
	"net/http"

	core "orb.local/core/llm"
	"orb.local/orbd/infrastructure/keychain"
)

// Secrets reads a key for a keychain reference. The key is not logged.
type Secrets interface {
	Lookup(context.Context, string) (string, error)
}

// NewRegistry builds the models selected by the daemon's profile configuration.
// A nil secret store uses the login keychain. Empty KeyRef allows local models
// that accept unauthenticated requests.
func NewRegistry(profiles []core.Profile, secrets Secrets, client *http.Client) (core.Registry, error) {
	if secrets == nil {
		secrets = &keychain.Store{}
	}
	factory := func(p core.Profile) (core.Model, error) { return newModel(p, client, secrets) }
	return core.NewRegistry(profiles, map[core.Kind]core.Factory{
		core.OpenAICompatible: factory,
		core.Anthropic:        factory,
		core.Gemini:           factory,
	})
}
