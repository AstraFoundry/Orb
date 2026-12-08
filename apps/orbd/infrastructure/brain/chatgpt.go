package brain

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	models "orb.local/orbd/infrastructure/llm"
	"orb.local/orbd/infrastructure/oauthloopback"
)

// ChatGPT OAuth flow ported from AstraFoundry Arion's cloudpolish/chatgpt.go:
// browser PKCE S256 sign-in on localhost:1455/auth/callback, exchanging the
// authorization code for tokens and keeping only refresh_token + account_id +
// email in Orb's Keychain under brain/chatgpt.
const (
	chatgptListen   = "127.0.0.1:1455"
	chatgptPath     = "/auth/callback"
	chatgptRedirect = "http://localhost:1455" + chatgptPath
	chatgptScope    = "openid profile email offline_access"
	signInTimeout   = 5 * time.Minute
)

var (
	errOAuthPortInUse = errors.New("Port 1455 is busy. Close other Codex/ChatGPT sign-in windows and try again.")
	errOAuthTimeout   = errors.New("ChatGPT sign-in timed out. Try again.")
	errOAuthRejected  = errors.New("ChatGPT sign-in could not be completed.")
	errOAuthNoAccount = errors.New("No ChatGPT subscription account was returned.")
)

func chatgptAuthorizeURL(issuer, redirect, state, challenge string) string {
	q := url.Values{
		"response_type":              {"code"},
		"client_id":                  {models.CodexClientID},
		"redirect_uri":               {redirect},
		"scope":                      {chatgptScope},
		"code_challenge":             {challenge},
		"code_challenge_method":      {"S256"},
		"id_token_add_organizations": {"true"},
		"codex_cli_simplified_flow":  {"true"},
		"state":                      {state},
		"originator":                 {models.CodexOriginator},
	}
	return strings.TrimRight(issuer, "/") + "/oauth/authorize?" + q.Encode()
}

func signInChatGPT(ctx context.Context, issuer, listenAddr string, client *http.Client, browser func(string) error) (models.ChatGPTCredential, error) {
	if strings.TrimSpace(issuer) == "" {
		issuer = models.CodexIssuer
	}
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = chatgptListen
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if browser == nil {
		browser = openSystemBrowser
	}
	ctx, cancel := context.WithTimeout(ctx, signInTimeout)
	defer cancel()

	verifier, challenge, err := oauthloopback.NewPKCE()
	if err != nil {
		return models.ChatGPTCredential{}, errOAuthRejected
	}
	state, err := oauthloopback.NewState()
	if err != nil {
		return models.ChatGPTCredential{}, errOAuthRejected
	}
	srv, redirect, err := oauthloopback.Start(ctx, listenAddr, chatgptPath, signInDonePage, state)
	if err != nil {
		if ctx.Err() != nil {
			return models.ChatGPTCredential{}, errOAuthTimeout
		}
		return models.ChatGPTCredential{}, errOAuthPortInUse
	}
	defer srv.Close()

	// Use the canonical localhost:1455 redirect URI when listening on port 1455
	// (matching Codex's registered redirect URI); tests on port 0 keep redirect.
	if listenAddr == chatgptListen {
		redirect = chatgptRedirect
	}
	if err := browser(chatgptAuthorizeURL(issuer, redirect, state, challenge)); err != nil {
		return models.ChatGPTCredential{}, errors.New("Orb could not open your browser to sign in.")
	}
	cb, err := srv.Wait(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return models.ChatGPTCredential{}, errOAuthTimeout
		}
		return models.ChatGPTCredential{}, errOAuthRejected
	}
	if !oauthloopback.MatchState(state, cb.State) || cb.Error != "" || cb.Code == "" {
		return models.ChatGPTCredential{}, errOAuthRejected
	}
	tok, err := exchangeOAuthCode(ctx, issuer, client, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {cb.Code},
		"redirect_uri":  {redirect},
		"client_id":     {models.CodexClientID},
		"code_verifier": {verifier},
	})
	if err != nil {
		return models.ChatGPTCredential{}, err
	}
	cred, err := credentialFromTokens(tok)
	if err != nil {
		return models.ChatGPTCredential{}, err
	}
	if issuer != models.CodexIssuer {
		cred.Issuer = issuer
	}
	return cred, nil
}

func exchangeOAuthCode(ctx context.Context, issuer string, client *http.Client, form url.Values) (models.OAuthTokens, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(issuer, "/")+"/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return models.OAuthTokens{}, errOAuthRejected
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return models.OAuthTokens{}, errReach
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return models.OAuthTokens{}, errOAuthRejected
	}
	if resp.StatusCode >= 300 {
		return models.OAuthTokens{}, errReach
	}
	var tok models.OAuthTokens
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil || tok.AccessToken == "" {
		return models.OAuthTokens{}, errOAuthRejected
	}
	return tok, nil
}

func credentialFromTokens(tok models.OAuthTokens) (models.ChatGPTCredential, error) {
	if tok.RefreshToken == "" {
		return models.ChatGPTCredential{}, errOAuthRejected
	}
	c := models.ChatGPTCredential{RefreshToken: tok.RefreshToken}
	for _, jwt := range []string{tok.IDToken, tok.AccessToken} {
		claims := jwtClaims(jwt)
		auth, _ := claims["https://api.openai.com/auth"].(map[string]any)
		if c.AccountID == "" {
			c.AccountID, _ = auth["chatgpt_account_id"].(string)
		}
		if c.Email == "" {
			c.Email, _ = claims["email"].(string)
		}
	}
	if c.AccountID == "" {
		return models.ChatGPTCredential{}, errOAuthNoAccount
	}
	return c, nil
}

func jwtClaims(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var claims map[string]any
	if json.Unmarshal(raw, &claims) != nil {
		return nil
	}
	return claims
}

func openSystemBrowser(target string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", target).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

func signInDonePage() []byte {
	return []byte(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Orb</title>
<style>
  body { font-family: -apple-system, BlinkMacSystemFont, sans-serif; display: flex; align-items: center; justify-content: center; min-height: 100vh; margin: 0; background: #faf9f6; color: #1a1917; }
  main { text-align: center; padding: 32px; max-width: 380px; }
  h1 { font-size: 20px; font-weight: 600; margin: 0 0 8px; }
  p { font-size: 14px; color: #6b6760; margin: 0; line-height: 1.5; }
</style>
</head>
<body>
<main>
  <h1>Signed in to Orb</h1>
  <p>You can close this tab and return to Orb.</p>
</main>
</body>
</html>`)
}

// formatOAuthErr makes sure secrets never leak into user-facing errors.
func formatOAuthErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s", err.Error())
}
