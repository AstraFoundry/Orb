// Package brain connects language models the daemon thinks with.
// Keys stay in the macOS keychain. State only ever sees names.
package brain

import (
	"net/url"
	"strings"

	"orb.local/core/llm"
)

// Static fallbacks, used only when a provider's model list is empty.
// A non-empty list uses DefaultModel instead (Arion's fast tier).
const (
	modelDeepSeek  = "deepseek-flash"
	modelDashScope = "qwen-plus"
	modelOpenAI    = "gpt-6.2-sol"
	modelAnthropic = "claude-sonnet-5-5"
	modelGemini    = "gemini-3.8-flash"
	modelRouter    = "openai/gpt-6.2-sol"
	modelLocal     = "local"
)

type spec struct {
	ID           string
	Kind         llm.Kind
	DefaultModel string
	// FixedBase is the endpoint Orb uses. Compatible and local servers
	// take the user's base instead.
	FixedBase string
	NeedsBase bool
	Local     bool
}

var providers = []spec{
	{ID: "deepseek", Kind: llm.OpenAICompatible, DefaultModel: modelDeepSeek, FixedBase: "https://api.deepseek.com"},
	{ID: "dashscope", Kind: llm.OpenAICompatible, DefaultModel: modelDashScope, FixedBase: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
	{ID: "openai", Kind: llm.OpenAICompatible, DefaultModel: modelOpenAI, FixedBase: "https://api.openai.com/v1"},
	{ID: "chatgpt", Kind: llm.Codex, DefaultModel: modelOpenAI, FixedBase: "https://chatgpt.com/backend-api/codex"},
	{ID: "anthropic", Kind: llm.Anthropic, DefaultModel: modelAnthropic},
	{ID: "google", Kind: llm.Gemini, DefaultModel: modelGemini},
	{ID: "openrouter", Kind: llm.OpenAICompatible, DefaultModel: modelRouter, FixedBase: "https://openrouter.ai/api/v1"},
	{ID: "openai-compatible", Kind: llm.OpenAICompatible, DefaultModel: modelOpenAI, NeedsBase: true},
	{ID: "anthropic-compatible", Kind: llm.Anthropic, DefaultModel: modelAnthropic, NeedsBase: true},
	{ID: "local", Kind: llm.OpenAICompatible, DefaultModel: modelLocal, NeedsBase: true, Local: true},
}

func specByID(id string) (spec, bool) {
	for _, s := range providers {
		if s.ID == id {
			return s, true
		}
	}
	return spec{}, false
}

// Known reports a provider Orb can connect. ChatGPT is not one of them.
func Known(id string) bool {
	_, ok := specByID(id)
	return ok
}

// Label is the provider's name in health ("DeepSeek", "Gemini").
func Label(provider string) string {
	switch provider {
	case "deepseek":
		return "DeepSeek"
	case "dashscope":
		return "Qwen (DashScope)"
	case "openai":
		return "OpenAI"
	case "chatgpt":
		return "ChatGPT (OAuth)"
	case "anthropic":
		return "Anthropic"
	case "google":
		return "Gemini"
	case "openrouter":
		return "OpenRouter"
	case "openai-compatible":
		return "OpenAI compatible"
	case "anthropic-compatible":
		return "Anthropic compatible"
	case "local":
		return "Local"
	default:
		return provider
	}
}

// ProviderOf recovers the provider id from a saved profile.
func ProviderOf(p llm.Profile) string {
	const prefix = "brain/"
	if strings.HasPrefix(p.KeyRef, prefix) {
		id := strings.TrimPrefix(p.KeyRef, prefix)
		if id == "deepseek-shared" {
			return "deepseek"
		}
		if Known(id) {
			return id
		}
	}
	switch p.Kind {
	case llm.Codex:
		return "chatgpt"
	case llm.Gemini:
		return "google"
	case llm.Anthropic:
		if p.BaseURL != "" {
			return "anthropic-compatible"
		}
		return "anthropic"
	}
	host := hostOf(p.BaseURL)
	switch {
	case host == "" || host == "127.0.0.1" || host == "localhost":
		return "local"
	case host == "api.deepseek.com" || strings.HasSuffix(host, ".deepseek.com"):
		return "deepseek"
	case host == "dashscope.aliyuncs.com" || host == "dashscope-intl.aliyuncs.com" || host == "dashscope-us.aliyuncs.com":
		return "dashscope"
	case host == "api.openai.com":
		return "openai"
	case host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai"):
		return "openrouter"
	default:
		return "openai-compatible"
	}
}

// Detail is the health line for a profile: "DeepSeek · deepseek-flash".
func Detail(p llm.Profile) string {
	name := Label(ProviderOf(p))
	if p.Model == "" {
		return name
	}
	return name + " · " + p.Model
}

// ProfileFor builds the profile Orb stores. An empty model uses the static
// fallback; Connect replaces it when the provider lists a chat model. The
// key itself is never part of the profile.
func ProfileFor(provider, model, base string) (llm.Profile, error) {
	s, ok := specByID(provider)
	if !ok {
		return llm.Profile{}, errProvider
	}
	model = strings.TrimSpace(model)
	if model == "" {
		model = s.DefaultModel
	}
	base = strings.TrimSpace(base)
	if s.FixedBase != "" && (s.ID != "dashscope" || base == "") {
		base = s.FixedBase
	}
	if s.NeedsBase {
		norm, err := normalizeBase(base)
		if err != nil {
			return llm.Profile{}, err
		}
		base = norm
	} else if base != "" {
		norm, err := normalizeBase(base)
		if err != nil {
			return llm.Profile{}, err
		}
		base = norm
	}
	p := llm.Profile{ID: s.ID, Kind: s.Kind, BaseURL: base, Model: model}
	if !s.Local {
		p.KeyRef = "brain/" + s.ID
	}
	return p, nil
}

func normalizeBase(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", errBase
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errBaseInvalid
	}
	return raw, nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}
