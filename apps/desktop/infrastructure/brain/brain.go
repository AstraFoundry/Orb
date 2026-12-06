// Package brain implements application.Brain over an OpenAI-compatible
// chat completions endpoint. DeepSeek is the default: model deepseek-flash,
// thinking disabled, streamed, with a keep-alive HTTP/2 client.
package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"orb.local/core/application"
	"orb.local/desktop/infrastructure/keychain"
)

const (
	deepSeekBase  = "https://api.deepseek.com"
	deepSeekModel = "deepseek-flash"
)

// SecretSource reads a generic password. *keychain.Store implements it.
type SecretSource interface {
	Read(ctx context.Context, service, account string) (string, error)
}

// Config selects the model and where its key lives.
type Config struct {
	Provider application.BrainProvider
	Model    string
	BaseURL  string
	// APIKey overrides the keychain. Tests use it. It is never logged.
	APIKey string
	// Secrets is queried when APIKey is empty.
	Secrets SecretSource
	// HTTP is the shared client. Nil uses a warm HTTP/2 keep-alive client.
	HTTP *http.Client
	// ToolChoice, when set, forces that function. Empty leaves the API default.
	ToolChoice string
	Log        *slog.Logger
}

// Client is a Brain backed by chat completions.
type Client struct {
	provider   application.BrainProvider
	model      string
	baseURL    string
	apiKey     string
	secrets    SecretSource
	http       *http.Client
	toolChoice string
	log        *slog.Logger
}

// New builds a client. The HTTP client is safe to reuse across turns.
func New(cfg Config) *Client {
	provider := cfg.Provider
	if provider == "" {
		provider = application.BrainDeepSeek
	}
	model := cfg.Model
	base := strings.TrimRight(cfg.BaseURL, "/")
	if provider == application.BrainDeepSeek {
		if model == "" {
			model = deepSeekModel
		}
		if base == "" {
			base = deepSeekBase
		}
	}
	hc := cfg.HTTP
	if hc == nil {
		hc = newClient()
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	return &Client{
		provider:   provider,
		model:      model,
		baseURL:    base,
		apiKey:     cfg.APIKey,
		secrets:    cfg.Secrets,
		http:       hc,
		toolChoice: cfg.ToolChoice,
		log:        log,
	}
}

// newClient returns an HTTP/2-capable client with keep-alive. It has no
// overall timeout; each call passes its own context.
func newClient() *http.Client {
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
	return &http.Client{Transport: tr}
}

// Stream sends one turn and returns deltas until the model stops, the stream
// ends, or ctx is cancelled. Cancellation aborts the HTTP body.
// Setup failures return an error and a nil channel. Mid-stream failures arrive
// as a BrainDelta with Err and Done set; the channel is then closed.
func (c *Client) Stream(ctx context.Context, messages []application.ChatMessage, tools []application.ToolSpec) (<-chan application.BrainDelta, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	resp, key, err := c.post(ctx, true, messages, tools, 0)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, c.httpErr(resp, key)
	}
	ch := make(chan application.BrainDelta, 32)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		st := &streamState{}
		err := decodeSSE(resp.Body, st, func(d application.BrainDelta) bool {
			select {
			case ch <- d:
				return true
			case <-ctx.Done():
				return false
			}
		})
		if err != nil {
			if ctx.Err() != nil {
				err = ctx.Err()
			}
			st.emit(application.BrainDelta{Done: true, Err: err}, func(d application.BrainDelta) bool {
				select {
				case ch <- d:
					return true
				case <-ctx.Done():
					return false
				}
			})
		}
	}()
	return ch, nil
}

// Warm sends a one-token request so the TLS session and the idle connection
// are ready for the first real turn.
func (c *Client) Warm(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	resp, key, err := c.post(ctx, false, []application.ChatMessage{{
		Role:    "user",
		Content: "hi",
	}}, nil, 1)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("brain: warm: %w", c.httpErr(resp, key))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

// Check probes the endpoint and reports readiness. Detail is a short
// user-facing sentence and never contains the API key.
func (c *Client) Check(ctx context.Context) application.Dependency {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	resp, key, err := c.post(ctx, false, []application.ChatMessage{{
		Role:    "user",
		Content: "hi",
	}}, nil, 1)
	if err != nil {
		c.log.Warn("brain check", "err", redact(key, err.Error()))
		return application.Dependency{
			State:    application.Unavailable,
			Detail:   c.unavailableDetail(err),
			Progress: -1,
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		c.log.Warn("brain check", "status", resp.StatusCode)
		return application.Dependency{
			State:    application.Unavailable,
			Detail:   c.providerName() + " is not answering.",
			Progress: -1,
		}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return application.Dependency{
		State:    application.Ready,
		Detail:   c.providerName() + " · " + c.modelName(),
		Progress: -1,
	}
}

func (c *Client) post(ctx context.Context, stream bool, messages []application.ChatMessage, tools []application.ToolSpec, maxTokens int) (*http.Response, string, error) {
	key, err := c.key(ctx)
	if err != nil {
		return nil, "", err
	}
	base, err := c.resolveBase(ctx)
	if err != nil {
		return nil, key, err
	}
	model := c.modelName()
	if model == "" {
		return nil, key, fmt.Errorf("brain: model is empty")
	}
	body, err := c.payload(model, stream, messages, tools, maxTokens)
	if err != nil {
		return nil, key, err
	}
	endpoint := endpoint(base)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, key, fmt.Errorf("brain: request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	if stream {
		req.Header.Set("Accept", "text/event-stream")
	}
	c.log.Debug("brain request", "model", model, "stream", stream)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, key, fmt.Errorf("brain: %w", err)
	}
	return resp, key, nil
}

func (c *Client) payload(model string, stream bool, messages []application.ChatMessage, tools []application.ToolSpec, maxTokens int) ([]byte, error) {
	out := map[string]any{
		"model":    model,
		"messages": encodeMessages(messages),
		"stream":   stream,
	}
	if maxTokens > 0 {
		out["max_tokens"] = maxTokens
	}
	if len(tools) > 0 {
		out["tools"] = encodeTools(tools)
	}
	if c.toolChoice != "" {
		out["tool_choice"] = map[string]any{
			"type":     "function",
			"function": map[string]string{"name": c.toolChoice},
		}
	}
	if c.disableThinking() {
		out["thinking"] = map[string]string{"type": "disabled"}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("brain: encode: %w", err)
	}
	return b, nil
}

func (c *Client) disableThinking() bool {
	if c.provider == application.BrainDeepSeek || c.provider == "" {
		return true
	}
	u, err := url.Parse(c.baseURL)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(u.Host), "deepseek.com")
}

func (c *Client) key(ctx context.Context) (string, error) {
	if c.apiKey != "" {
		return strings.TrimSpace(c.apiKey), nil
	}
	if c.secrets == nil {
		return "", fmt.Errorf("brain: API key is not configured")
	}
	service, account := c.keyLoc()
	k, err := c.secrets.Read(ctx, service, account)
	if err != nil {
		return "", fmt.Errorf("brain: API key: %w", err)
	}
	k = strings.TrimSpace(k)
	if k == "" {
		return "", fmt.Errorf("brain: API key is empty")
	}
	return k, nil
}

func (c *Client) keyLoc() (service, account string) {
	if c.provider == application.BrainOpenAICompatible {
		return keychain.Service, keychain.OpenAIAccount
	}
	return keychain.DeepSeekService, keychain.DeepSeekAccount
}

func (c *Client) resolveBase(ctx context.Context) (string, error) {
	if c.baseURL != "" {
		return c.baseURL, nil
	}
	if c.provider == application.BrainOpenAICompatible && c.secrets != nil {
		b, err := c.secrets.Read(ctx, keychain.Service, keychain.OpenAIBaseAccount)
		if err == nil {
			b = strings.TrimSpace(b)
			if b != "" {
				return strings.TrimRight(b, "/"), nil
			}
		}
	}
	if c.provider == application.BrainDeepSeek {
		return deepSeekBase, nil
	}
	return "", fmt.Errorf("brain: base URL is empty")
}

func (c *Client) modelName() string {
	if c.model != "" {
		return c.model
	}
	if c.provider == application.BrainDeepSeek || c.provider == "" {
		return deepSeekModel
	}
	return ""
}

func (c *Client) providerName() string {
	if c.provider == application.BrainOpenAICompatible {
		return "OpenAI-compatible"
	}
	return "DeepSeek"
}

func (c *Client) unavailableDetail(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "API key") {
		if c.provider == application.BrainOpenAICompatible {
			return "OpenAI-compatible key is not in the keychain."
		}
		return "DeepSeek key is not in the keychain."
	}
	return c.providerName() + " is not answering."
}

func (c *Client) httpErr(resp *http.Response, key string) error {
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	text := redact(key, strings.TrimSpace(string(snippet)))
	if len(text) > 200 {
		text = text[:200]
	}
	if text == "" {
		return fmt.Errorf("brain: HTTP %d", resp.StatusCode)
	}
	return fmt.Errorf("brain: HTTP %d: %s", resp.StatusCode, text)
}

func endpoint(base string) string {
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

func redact(secret, msg string) string {
	if secret == "" || len(secret) < 8 {
		return msg
	}
	return strings.ReplaceAll(msg, secret, "<redacted>")
}

type outToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type outMessage struct {
	Role       string        `json:"role"`
	Content    string        `json:"content"`
	ToolCalls  []outToolCall `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
}

func encodeMessages(in []application.ChatMessage) []outMessage {
	out := make([]outMessage, 0, len(in))
	for _, m := range in {
		msg := outMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID}
		for _, tc := range m.ToolCalls {
			var call outToolCall
			call.ID = tc.ID
			call.Type = "function"
			call.Function.Name = tc.Name
			call.Function.Arguments = tc.Arguments
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
		out = append(out, msg)
	}
	return out
}

func encodeTools(specs []application.ToolSpec) []map[string]any {
	out := make([]map[string]any, 0, len(specs))
	for _, s := range specs {
		params := any(s.Parameters)
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        s.Name,
				"description": s.Description,
				"parameters":  params,
			},
		})
	}
	return out
}
