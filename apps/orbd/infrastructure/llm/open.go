package llm

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AstraFoundry/republic"
	core "orb.local/core/llm"
)

// CatalogTimeout bounds a model-list or key check. It matches the previous
// probe so a bad key cannot hang Connect.
const CatalogTimeout = 15 * time.Second

// ErrKeyRejected, ErrUnreachable, ErrNoCatalog, and ErrModelMissing are
// transport results. They never include a key or a response body. Brain maps
// them onto the sentences the user sees.
var (
	ErrKeyRejected  = errors.New("model key rejected")
	ErrUnreachable  = errors.New("model unreachable")
	ErrNoCatalog    = errors.New("model catalog unavailable")
	ErrModelMissing = errors.New("model missing")
)

// Catalog lists model ids from Republic. A 404 or a provider that cannot
// list returns ErrNoCatalog so the caller can fall back to one tiny chat.
func Catalog(ctx context.Context, profile core.Profile, key string, client *http.Client) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, CatalogTimeout)
	defer cancel()
	var (
		provider *republic.Provider
		err      error
	)
	if identify(profile) == "chatgpt" {
		provider, _, _, err = openCodex(ctx, profile, key, client, CatalogTimeout)
	} else {
		provider, err = open(profile, key, client, CatalogTimeout)
	}
	if err != nil {
		return nil, classifyList(err, key)
	}
	defer provider.Close()
	infos, err := provider.ListModels(ctx)
	if err != nil {
		return nil, classifyList(err, key)
	}
	ids := make([]string, 0, len(infos))
	seen := map[string]bool{}
	for _, info := range infos {
		if info.ID != "" && !seen[info.ID] {
			seen[info.ID] = true
			ids = append(ids, info.ID)
		}
	}
	return ids, nil
}

// Probe sends one tiny chat. It is only for a provider that has no model list.
func Probe(ctx context.Context, profile core.Profile, key string, client *http.Client) error {
	ctx, cancel := context.WithTimeout(ctx, CatalogTimeout)
	defer cancel()
	var (
		provider *republic.Provider
		err      error
	)
	if identify(profile) == "chatgpt" {
		provider, _, _, err = openCodex(ctx, profile, key, client, CatalogTimeout)
	} else {
		provider, err = open(profile, key, client, CatalogTimeout)
	}
	if err != nil {
		return classifyProbe(err, key)
	}
	defer provider.Close()
	chat, err := provider.GetModel(profile.Model)
	if err != nil {
		return classifyProbe(err, key)
	}
	format, dialect := wireOf(chat)
	opts := republic.Options{}
	if dialect != "codex" && profile.Kind != core.Codex {
		opts["max_tokens"] = 1
	}
	if format == "chat" && dialect == "deepseek" && deepseekHost(profile.BaseURL) {
		opts["extra_body"] = map[string]any{"thinking": map[string]any{"type": "disabled"}}
	}
	_, err = chat.Chat(ctx, "hi", opts)
	return classifyProbe(err, key)
}

// open builds the Republic provider Arion would, for Orb's provider ids.
// Keys are passed in. An empty key does not fall through to REPUBLIC_* env vars.
func open(profile core.Profile, key string, client *http.Client, timeout time.Duration) (*republic.Provider, error) {
	if err := checkBase(profile.BaseURL); err != nil {
		return nil, err
	}
	id := identify(profile)
	base := endpointBase(id, profile.BaseURL)
	cfg := providerConfig(key, base, client, timeout)
	switch id {
	case "openai", "openrouter", "deepseek", "anthropic", "google":
		return republic.GetProvider(id, cfg)
	case "anthropic-compatible":
		return republic.NewProvider(republic.ProviderSpec{
			Name: "anthropic", APIBase: base, AuthHeader: "x-api-key", Formats: []string{"messages"},
		}, cfg)
	case "local":
		if ollama, ok := ollamaBase(profile.BaseURL); ok {
			cfg.APIBase = ollama
			return republic.GetProvider("ollama", cfg)
		}
		return republic.NewProvider(chatSpec(base), cfg)
	default:
		return republic.NewProvider(chatSpec(base), cfg)
	}
}

// chatSpec is OpenAI-compatible chat on the caller's base URL.
// The dialect is deepseek because that is when Republic replays
// reasoning_content and sends max_tokens, which the previous chat adapter
// did for every host. Thinking is switched only for DeepSeek's own API.
func chatSpec(base string) republic.ProviderSpec {
	return republic.ProviderSpec{Name: "deepseek", APIBase: base, Formats: []string{"chat"}}
}

func providerConfig(key, base string, client *http.Client, timeout time.Duration) republic.ProviderConfig {
	retries := 0
	cfg := republic.ProviderConfig{
		APIKey:     key,
		APIBase:    base,
		HTTPClient: prepareClient(client, timeout),
		MaxRetries: &retries,
	}
	if strings.TrimSpace(key) == "" {
		// A non-empty APIKey stops Republic from reading REPUBLIC_*_API_KEY.
		// Auth replaces the bearer header so a local server stays anonymous.
		cfg.APIKey = "unused"
		cfg.Auth = republic.AuthFunc(func(context.Context, *http.Request) error { return nil })
	}
	return cfg
}

func prepareClient(client *http.Client, timeout time.Duration) *http.Client {
	if client == nil {
		client = &http.Client{}
	}
	clone := *client
	if timeout > 0 && (clone.Timeout == 0 || clone.Timeout > timeout) {
		clone.Timeout = timeout
	}
	base := clone.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	clone.Transport = roundTripper(func(req *http.Request) (*http.Response, error) {
		resp, err := base.RoundTrip(req)
		if err != nil || resp == nil || resp.StatusCode != http.StatusOK || resp.Body == nil {
			return resp, err
		}
		resp.Body = maybeRewrite(req.URL.Path, resp.Body)
		return resp, nil
	})
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &clone
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func identify(profile core.Profile) string {
	const prefix = "brain/"
	if rest, ok := strings.CutPrefix(profile.KeyRef, prefix); ok {
		if rest == "deepseek-shared" {
			rest = "deepseek"
		}
		switch rest {
		case "chatgpt", "deepseek", "dashscope", "openai", "anthropic", "google", "openrouter",
			"openai-compatible", "anthropic-compatible", "local":
			return rest
		}
	}
	switch profile.Kind {
	case core.Codex:
		return "chatgpt"
	case core.Gemini:
		return "google"
	case core.Anthropic:
		if profile.BaseURL != "" && hostOf(profile.BaseURL) != "api.anthropic.com" {
			return "anthropic-compatible"
		}
		return "anthropic"
	}
	return hostProvider(profile.BaseURL)
}

func hostProvider(raw string) string {
	host := hostOf(raw)
	switch {
	case host == "" || host == "127.0.0.1" || host == "localhost" || host == "::1":
		return "local"
	case host == "api.deepseek.com" || strings.HasSuffix(host, ".deepseek.com"):
		return "deepseek"
	case host == "api.openai.com":
		return "openai"
	case host == "openrouter.ai" || strings.HasSuffix(host, ".openrouter.ai"):
		return "openrouter"
	case host == "api.anthropic.com":
		return "anthropic"
	case host == "generativelanguage.googleapis.com":
		return "google"
	default:
		return "openai-compatible"
	}
}

func endpointBase(id, raw string) string {
	switch id {
	case "anthropic", "anthropic-compatible":
		return withDefaultPath(raw, "https://api.anthropic.com/v1", "/v1")
	case "google":
		return withDefaultPath(raw, "https://generativelanguage.googleapis.com/v1beta", "/v1beta")
	case "openai":
		return orDefault(raw, "https://api.openai.com/v1")
	case "openrouter":
		return orDefault(raw, "https://openrouter.ai/api/v1")
	case "deepseek":
		return orDefault(raw, "https://api.deepseek.com")
	default:
		return strings.TrimRight(raw, "/")
	}
}

func withDefaultPath(raw, fallback, path string) string {
	if strings.TrimSpace(raw) == "" {
		return fallback
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return strings.TrimRight(raw, "/")
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = path
	}
	return strings.TrimRight(u.String(), "/")
}

func orDefault(raw, fallback string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return fallback
	}
	return raw
}

func ollamaBase(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Port() != "11434" {
		return "", false
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1"
	}
	return strings.TrimRight(u.String(), "/"), true
}

func deepseekHost(raw string) bool {
	host := hostOf(raw)
	return host == "api.deepseek.com" || strings.HasSuffix(host, ".deepseek.com")
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func checkBase(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid model base URL")
	}
	return nil
}

func classifyList(err error, key string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrKeyRejected) || errors.Is(err, ErrUnreachable) || errors.Is(err, ErrNoCatalog) || errors.Is(err, ErrModelMissing) {
		return err
	}
	if key != "" && strings.Contains(err.Error(), key) {
		return ErrKeyRejected
	}
	var failure *republic.Error
	if errors.As(err, &failure) {
		switch {
		case failure.Kind == republic.ErrUnsupportedFeature || failure.StatusCode == http.StatusNotFound:
			return ErrNoCatalog
		case failure.StatusCode == http.StatusUnauthorized || failure.StatusCode == http.StatusForbidden:
			return ErrKeyRejected
		case failure.Kind == republic.ErrConnection || failure.Kind == republic.ErrTimeout:
			return ErrUnreachable
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrUnreachable
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return ErrUnreachable
	}
	return errors.New("the model list could not be read")
}

func classifyProbe(err error, key string) error {
	if err == nil {
		return nil
	}
	if key != "" && strings.Contains(err.Error(), key) {
		return ErrKeyRejected
	}
	var failure *republic.Error
	if errors.As(err, &failure) {
		switch failure.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return ErrKeyRejected
		case http.StatusNotFound:
			return ErrModelMissing
		}
		if failure.Kind == republic.ErrConnection || failure.Kind == republic.ErrTimeout {
			return ErrUnreachable
		}
		if failure.StatusCode == http.StatusBadRequest && strings.Contains(strings.ToLower(failure.Body), "model") &&
			(key == "" || !strings.Contains(failure.Body, key)) {
			return ErrModelMissing
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrUnreachable
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return ErrUnreachable
	}
	return errors.New("the model could not be checked")
}

func wireOf(chat *republic.ChatModel) (format, dialect string) {
	if chat == nil || chat.Format == nil {
		return "", ""
	}
	if wired, ok := chat.Format.(republic.WireFormat); ok {
		return wired.Format, wired.Dialect
	}
	return chat.Format.Name(), ""
}
