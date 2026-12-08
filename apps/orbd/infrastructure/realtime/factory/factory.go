// Package factory selects a realtime voice provider from user settings.
// Native providers are used when a key is available. Cascade is the fallback.
// API keys are read through SecretLookup and are never logged.
package factory

import (
	"context"
	"log/slog"
	"os"
	"strings"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/hearing"
	"orb.local/orbd/infrastructure/keychain"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/realtime/dashscope"
	"orb.local/orbd/infrastructure/realtime/gemini"
	"orb.local/orbd/infrastructure/realtime/openai"
)

// SecretLookup resolves a keychain account to a secret. keychain.Store implements it.
// The returned secret must not be logged.
type SecretLookup interface {
	Lookup(ctx context.Context, ref string) (string, error)
}

// Keychain accounts under keychain.Service. Store.Lookup reads them.
// Environment variables are used only when the keychain value is empty or the lookup fails.
const (
	AccountDashScope = "realtime/dashscope"
	AccountOpenAI    = "realtime/openai"
	AccountGemini    = "realtime/gemini"

	envDashScope = "DASHSCOPE_API_KEY"
	envOpenAI    = "OPENAI_API_KEY"
	envGemini    = "GEMINI_API_KEY"

	// Defaults match the models the adapters accept. DashScope classifies
	// qwen-omni-* as Omni. OpenAI and Gemini accept any non-empty model name;
	// these are the GA Realtime and Live native-audio models the adapters are written for.
	defaultDashScopeModel = "qwen-omni-turbo-realtime"
	defaultOpenAIModel    = "gpt-realtime"
	defaultGeminiModel    = "gemini-2.5-flash-native-audio-preview"
)

var _ SecretLookup = (*keychain.Store)(nil)

type nativeSpec struct {
	id      string
	account string
	env     string
	model   string
	build   func(model, key, endpoint string) realtime.Provider
}

// Probe order for automatic selection: DashScope, then OpenAI, then Gemini.
var nativeProviders = []nativeSpec{
	{id: "dashscope", account: AccountDashScope, env: envDashScope, model: defaultDashScopeModel, build: func(model, key, endpoint string) realtime.Provider {
		return dashscope.Provider{Endpoint: endpoint, Model: model, APIKey: key}
	}},
	{id: "openai", account: AccountOpenAI, env: envOpenAI, model: defaultOpenAIModel, build: func(model, key, endpoint string) realtime.Provider {
		return openai.Provider{Endpoint: endpoint, Model: model, APIKey: key}
	}},
	{id: "gemini", account: AccountGemini, env: envGemini, model: defaultGeminiModel, build: func(model, key, endpoint string) realtime.Provider {
		return gemini.Provider{Endpoint: endpoint, Model: model, APIKey: key}
	}},
}

// Options customizes cascade speech engines and regional realtime endpoints.
type Options struct {
	Ear      *hearing.Ear
	Speech   application.Speech
	Endpoint func(provider string) string
}

// Select chooses a realtime provider from settings.
// Native providers win when configured. An explicit provider with no key, an
// unknown name, and an empty selection with no configured native provider all
// return cascade. cleanup releases provider resources; native providers hold
// none until Open. Cascade shares the daemon's hearing ear when SelectWith
// is given one, and otherwise owns the ear it creates.
func Select(ctx context.Context, settings application.Settings, fallbackModel llm.Model, keys SecretLookup, log *slog.Logger) (realtime.Provider, string, func()) {
	return SelectWithOptions(ctx, settings, fallbackModel, keys, log, Options{})
}

// SelectWith is Select with the daemon's shared hearing ear.
func SelectWith(ctx context.Context, settings application.Settings, fallbackModel llm.Model, keys SecretLookup, log *slog.Logger, ear *hearing.Ear) (realtime.Provider, string, func()) {
	return SelectWithOptions(ctx, settings, fallbackModel, keys, log, Options{Ear: ear})
}

// SelectWithOptions is Select with shared hearing, routed speech synthesis,
// and optional regional realtime endpoints.
func SelectWithOptions(ctx context.Context, settings application.Settings, fallbackModel llm.Model, keys SecretLookup, log *slog.Logger, opts Options) (realtime.Provider, string, func()) {
	if ctx == nil {
		ctx = context.Background()
	}
	choice := strings.TrimSpace(settings.Realtime)
	switch choice {
	case "":
		if provider, id, ok := firstConfigured(ctx, settings, keys, opts.Endpoint); ok {
			return provider, id, func() {}
		}
		return cascadeProvider(fallbackModel, opts.Ear, opts.Speech)
	case "cascade":
		return cascadeProvider(fallbackModel, opts.Ear, opts.Speech)
	default:
		spec, known := findNative(choice)
		if known {
			if provider, ok := configuredNative(ctx, settings, keys, spec, opts.Endpoint); ok {
				return provider, spec.id, func() {}
			}
		}
		warnFallback(log, choice)
		return cascadeProvider(fallbackModel, opts.Ear, opts.Speech)
	}
}

func firstConfigured(ctx context.Context, settings application.Settings, keys SecretLookup, endpoint func(string) string) (realtime.Provider, string, bool) {
	for _, spec := range nativeProviders {
		provider, ok := configuredNative(ctx, settings, keys, spec, endpoint)
		if ok {
			return provider, spec.id, true
		}
	}
	return nil, "", false
}

func findNative(id string) (nativeSpec, bool) {
	for _, spec := range nativeProviders {
		if spec.id == id {
			return spec, true
		}
	}
	return nativeSpec{}, false
}

func configuredNative(ctx context.Context, settings application.Settings, keys SecretLookup, spec nativeSpec, endpoint func(string) string) (realtime.Provider, bool) {
	model := strings.TrimSpace(settings.RealtimeModel)
	if model == "" {
		model = spec.model
	}
	ep := ""
	if endpoint != nil {
		ep = endpoint(spec.id)
	}
	provider := spec.build(model, lookupSecret(ctx, keys, spec.account, spec.env), ep)
	return provider, provider.Configured()
}

func lookupSecret(ctx context.Context, keys SecretLookup, ref, env string) string {
	if keys != nil {
		value, err := keys.Lookup(ctx, ref)
		if err == nil {
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		}
	}
	return strings.TrimSpace(os.Getenv(env))
}

func cascadeProvider(model llm.Model, ear *hearing.Ear, voice application.Speech) (realtime.Provider, string, func()) {
	if ear != nil || voice != nil {
		provider := cascade.NewCustom(model, ear, voice)
		return provider, provider.ID(), provider.Close
	}
	provider := cascade.New(model)
	return provider, provider.ID(), provider.Close
}

func warnFallback(log *slog.Logger, provider string) {
	if log == nil {
		return
	}
	log.Warn("realtime provider unavailable; falling back to cascade", "provider", provider)
}
