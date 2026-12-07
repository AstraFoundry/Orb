package factory

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"orb.local/core/application"
	"orb.local/core/llm"
	"orb.local/core/realtime"
	"orb.local/orbd/infrastructure/realtime/cascade"
	"orb.local/orbd/infrastructure/realtime/dashscope"
	"orb.local/orbd/infrastructure/realtime/gemini"
	"orb.local/orbd/infrastructure/realtime/openai"
)

type mapKeys map[string]string

func (m mapKeys) Lookup(_ context.Context, ref string) (string, error) {
	value, ok := m[ref]
	if !ok {
		return "", errors.New("secret is not in the test keychain")
	}
	return value, nil
}

type idleModel struct{}

func (idleModel) Stream(context.Context, llm.Request) (<-chan llm.Delta, error) {
	out := make(chan llm.Delta)
	close(out)
	return out, nil
}

func clearRealtimeEnv(t *testing.T) {
	t.Helper()
	t.Setenv(envDashScope, "")
	t.Setenv(envOpenAI, "")
	t.Setenv(envGemini, "")
}

func TestSelectExplicitCascade(t *testing.T) {
	clearRealtimeEnv(t)
	provider, id, cleanup := Select(context.Background(), application.Settings{Realtime: "cascade"}, idleModel{}, mapKeys{
		AccountDashScope: "dashscope-key",
	}, nil)
	defer cleanup()
	if id != "cascade" || provider.ID() != "cascade" || !provider.Configured() {
		t.Fatalf("selected %s configured %v", id, provider.Configured())
	}
	if _, ok := provider.(*cascade.Provider); !ok {
		t.Fatalf("provider %T", provider)
	}
}

func TestSelectExplicitNativeProvidersUseDefaultModels(t *testing.T) {
	clearRealtimeEnv(t)
	cases := []struct {
		id, account, model string
	}{
		{"dashscope", AccountDashScope, defaultDashScopeModel},
		{"openai", AccountOpenAI, defaultOpenAIModel},
		{"gemini", AccountGemini, defaultGeminiModel},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			provider, id, cleanup := Select(context.Background(), application.Settings{Realtime: tc.id}, idleModel{}, mapKeys{
				tc.account: "native-key",
			}, nil)
			defer cleanup()
			if id != tc.id || provider.ID() != tc.id || !provider.Configured() {
				t.Fatalf("selected %s configured %v", id, provider.Configured())
			}
			if got := providerModel(provider); got != tc.model {
				t.Fatalf("model = %s, want %s", got, tc.model)
			}
			if providerKey(provider) != "native-key" {
				t.Fatal("provider was not configured with the keychain secret")
			}
		})
	}
}

func TestSelectUsesRealtimeModelWhenSet(t *testing.T) {
	clearRealtimeEnv(t)
	provider, id, cleanup := Select(context.Background(), application.Settings{
		Realtime: "openai", RealtimeModel: "gpt-realtime-2.1",
	}, nil, mapKeys{AccountOpenAI: "native-key"}, nil)
	defer cleanup()
	if id != "openai" || providerModel(provider) != "gpt-realtime-2.1" {
		t.Fatalf("selected %s model %s", id, providerModel(provider))
	}
}

func TestSelectAutoPrefersEarliestConfiguredNative(t *testing.T) {
	clearRealtimeEnv(t)
	cases := []struct {
		name string
		keys mapKeys
		want string
	}{
		{name: "dashscope", keys: mapKeys{AccountDashScope: "d", AccountOpenAI: "o", AccountGemini: "g"}, want: "dashscope"},
		{name: "openai", keys: mapKeys{AccountOpenAI: "o", AccountGemini: "g"}, want: "openai"},
		{name: "gemini", keys: mapKeys{AccountGemini: "g"}, want: "gemini"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider, id, cleanup := Select(context.Background(), application.Settings{}, idleModel{}, tc.keys, nil)
			defer cleanup()
			if id != tc.want || provider.ID() != tc.want || !provider.Configured() {
				t.Fatalf("selected %s configured %v", id, provider.Configured())
			}
		})
	}
}

func TestSelectMissingKeyFallsBackToCascade(t *testing.T) {
	clearRealtimeEnv(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	const canary = "unit-test-canary-secret"
	t.Setenv(envOpenAI, canary)
	provider, id, cleanup := Select(context.Background(), application.Settings{Realtime: "dashscope"}, idleModel{}, mapKeys{}, log)
	defer cleanup()
	if id != "cascade" || provider.ID() != "cascade" || !provider.Configured() {
		t.Fatalf("selected %s configured %v", id, provider.Configured())
	}
	text := buf.String()
	if !strings.Contains(text, "realtime provider unavailable; falling back to cascade") || !strings.Contains(text, "provider=dashscope") {
		t.Fatalf("log = %s", text)
	}
	if strings.Contains(text, canary) {
		t.Fatal("warning logged a secret")
	}
}

func TestSelectAutoWithoutKeysUsesCascadeQuietly(t *testing.T) {
	clearRealtimeEnv(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, id, cleanup := Select(context.Background(), application.Settings{}, idleModel{}, mapKeys{}, log)
	defer cleanup()
	if id != "cascade" {
		t.Fatalf("selected %s", id)
	}
	if buf.Len() != 0 {
		t.Fatalf("auto cascade logged %s", buf.String())
	}
}

func TestSelectEnvironmentFallback(t *testing.T) {
	clearRealtimeEnv(t)
	const fromEnv = "env-gemini-key"
	t.Setenv(envGemini, fromEnv)
	t.Run("lookup error", func(t *testing.T) {
		provider, id, cleanup := Select(context.Background(), application.Settings{Realtime: "gemini"}, nil, mapKeys{}, nil)
		defer cleanup()
		if id != "gemini" || providerKey(provider) != fromEnv {
			t.Fatal("environment key was not used after a keychain miss")
		}
	})
	t.Run("blank keychain value", func(t *testing.T) {
		provider, id, cleanup := Select(context.Background(), application.Settings{Realtime: "gemini"}, nil, mapKeys{AccountGemini: "  "}, nil)
		defer cleanup()
		if id != "gemini" || providerKey(provider) != fromEnv {
			t.Fatal("blank keychain value did not fall back to the environment")
		}
	})
}

func TestSelectKeychainWinsOverEnvironment(t *testing.T) {
	clearRealtimeEnv(t)
	t.Setenv(envOpenAI, "env-openai-key")
	provider, id, cleanup := Select(context.Background(), application.Settings{Realtime: "openai"}, nil, mapKeys{
		AccountOpenAI: "keychain-openai-key",
	}, nil)
	defer cleanup()
	if id != "openai" || providerKey(provider) != "keychain-openai-key" {
		t.Fatal("environment key replaced the keychain key")
	}
}

func TestSelectUnknownProviderFallsBack(t *testing.T) {
	clearRealtimeEnv(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	_, id, cleanup := Select(context.Background(), application.Settings{Realtime: "speech"}, idleModel{}, mapKeys{
		AccountOpenAI: "native-key",
	}, log)
	defer cleanup()
	if id != "cascade" || !strings.Contains(buf.String(), "provider=speech") {
		t.Fatalf("selected %s log %s", id, buf.String())
	}
}

func providerModel(provider realtime.Provider) string {
	switch p := provider.(type) {
	case dashscope.Provider:
		return p.Model
	case openai.Provider:
		return p.Model
	case gemini.Provider:
		return p.Model
	default:
		return ""
	}
}

func providerKey(provider realtime.Provider) string {
	switch p := provider.(type) {
	case dashscope.Provider:
		return p.APIKey
	case openai.Provider:
		return p.APIKey
	case gemini.Provider:
		return p.APIKey
	default:
		return ""
	}
}
