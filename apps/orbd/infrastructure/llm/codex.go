package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AstraFoundry/republic"
	core "orb.local/core/llm"
)

// Codex OAuth constants aligned with Arion's cloudpolish/chatgpt.go and
// Republic's codex provider.
const (
	CodexIssuer        = "https://auth.openai.com"
	CodexClientID      = "app_EMoamEEZ73f0CkXaXp7hrann"
	CodexAPIBase       = "https://chatgpt.com/backend-api/codex"
	CodexClientVersion = "1.0.0"
	CodexOriginator    = "orb"
)

// ChatGPTCredential is the non-access-token OAuth record stored in Keychain
// under brain/chatgpt. The access token stays in memory only.
type ChatGPTCredential struct {
	RefreshToken string `json:"refresh_token"`
	AccountID    string `json:"account_id"`
	Email        string `json:"email,omitempty"`
	Issuer       string `json:"issuer,omitempty"`
}

// OAuthTokens is the token endpoint response.
type OAuthTokens struct {
	IDToken      string `json:"id_token"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

// ParseChatGPTCredential decodes a stored brain/chatgpt Keychain item.
func ParseChatGPTCredential(raw string) (ChatGPTCredential, error) {
	var c ChatGPTCredential
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &c); err != nil {
		return ChatGPTCredential{}, errors.New("stored ChatGPT credential is invalid")
	}
	if strings.TrimSpace(c.RefreshToken) == "" || strings.TrimSpace(c.AccountID) == "" {
		return ChatGPTCredential{}, errors.New("stored ChatGPT credential is incomplete")
	}
	return c, nil
}

// MarshalChatGPTCredential encodes a ChatGPT credential for Keychain storage.
func MarshalChatGPTCredential(c ChatGPTCredential) (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// RefreshChatGPT trades a refresh token for fresh OAuth tokens.
func RefreshChatGPT(ctx context.Context, issuer string, client *http.Client, refresh string) (OAuthTokens, error) {
	if strings.TrimSpace(issuer) == "" {
		issuer = CodexIssuer
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refresh},
		"client_id":     {CodexClientID},
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(issuer, "/")+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return OAuthTokens{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return OAuthTokens{}, ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return OAuthTokens{}, ErrKeyRejected
	}
	if resp.StatusCode >= 300 {
		return OAuthTokens{}, fmt.Errorf("token endpoint HTTP %d", resp.StatusCode)
	}
	var tok OAuthTokens
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.AccessToken == "" {
		return OAuthTokens{}, ErrKeyRejected
	}
	if tok.RefreshToken == "" {
		tok.RefreshToken = refresh
	}
	return tok, nil
}

// codexSpec ports Arion's cloudpolish/provider.go codexSpec so Republic lists
// visible models from GET /models?client_version=1.0.0 and speaks responses.
func codexSpec(apiBase string) republic.ProviderSpec {
	if strings.TrimSpace(apiBase) == "" {
		apiBase = CodexAPIBase
	}
	return republic.ProviderSpec{
		Name:       "codex",
		APIBase:    strings.TrimRight(apiBase, "/"),
		ModelsPath: "/models",
		Formats:    []string{"responses"},
		ModelsParams: func(previous any) map[string]string {
			if previous != nil {
				return nil
			}
			return map[string]string{"client_version": CodexClientVersion}
		},
		ParseModels: func(data any) ([]republic.ModelInfo, error) {
			root, _ := data.(map[string]any)
			items, _ := root["models"].([]any)
			var out []republic.ModelInfo
			for _, x := range items {
				item, _ := x.(map[string]any)
				slug, _ := item["slug"].(string)
				if slug == "" || item["visibility"] == "hide" {
					continue
				}
				name, _ := item["display_name"].(string)
				out = append(out, republic.ModelInfo{ID: slug, DisplayName: name, Raw: item})
			}
			return out, nil
		},
	}
}

func openCodex(ctx context.Context, profile core.Profile, rawCred string, client *http.Client, timeout time.Duration) (*republic.Provider, *republic.TokenAuth, ChatGPTCredential, error) {
	cred, err := ParseChatGPTCredential(rawCred)
	if err != nil {
		return nil, nil, ChatGPTCredential{}, ErrKeyRejected
	}
	tok, err := RefreshChatGPT(ctx, cred.Issuer, client, cred.RefreshToken)
	if err != nil {
		return nil, nil, ChatGPTCredential{}, err
	}
	if tok.RefreshToken != "" {
		cred.RefreshToken = tok.RefreshToken
	}
	auth, err := republic.NewCodexAuth(map[string]any{
		"access_token":  tok.AccessToken,
		"refresh_token": tok.RefreshToken,
		"id_token":      tok.IDToken,
	}, cred.AccountID)
	if err != nil {
		return nil, nil, ChatGPTCredential{}, ErrKeyRejected
	}
	auth.HTTPClient = client
	retries := 0
	base := orDefault(profile.BaseURL, CodexAPIBase)
	headers := http.Header{}
	headers.Set("originator", CodexOriginator)
	cfg := republic.ProviderConfig{
		APIBase:    base,
		Auth:       auth,
		Headers:    headers,
		HTTPClient: prepareClient(client, timeout),
		MaxRetries: &retries,
	}
	p, err := republic.NewProvider(codexSpec(base), cfg)
	if err != nil {
		return nil, nil, ChatGPTCredential{}, err
	}
	return p, auth, cred, nil
}
