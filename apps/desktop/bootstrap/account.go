package bootstrap

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"orb.local/desktop/infrastructure/account"
	"orb.local/desktop/infrastructure/keystore"
	"orb.local/desktop/ui/shared/copy"
	"orb.local/desktop/ui/shared/runtime"
)

// accounts binds the AstraFoundry account service to the store (ADR 025).
// Signing in, restoring and signing out run off the main thread; the store
// only ever sees the profile, never a token.
type accounts struct {
	svc   *account.Service
	store *runtime.Store
	log   *slog.Logger

	mu     sync.Mutex
	cancel context.CancelFunc
}

var _ runtime.AccountActions = (*accounts)(nil)

const maxPictureBytes = 1 << 20

// startAccounts builds the account service and restores a stored sign-in.
// Previews keep no account.
func (a *App) startAccounts() {
	if a.opts.Preview {
		a.store.Accounts = &previewAccounts{store: a.store}
		return
	}
	store := keystore.OpenForProfile(profileName()).WithService(keystore.Service)
	svc, err := account.New(account.Config{}, account.Dependencies{
		Store: store,
		Browser: func(raw string) error {
			return mygo.Shell.OpenExternal(raw)
		},
		CallbackPage: func() []byte { return callbackPage(a.store.Copy()) },
	})
	if err != nil {
		a.opts.Log.Warn("account unavailable", "err", err)
		return
	}
	acc := &accounts{svc: svc, store: a.store, log: a.opts.Log}
	a.store.Accounts = acc
	go acc.restore()
}

// profileName separates the development build's Keychain item from the
// release one, as Arion does.
func profileName() string {
	if mygo.IsDev() {
		return "dev"
	}
	return ""
}

func (acc *accounts) set(fn func(*runtime.Account)) {
	acc.store.Apply(func() { fn(&acc.store.Account) })
}

// restore signs back in with a stored refresh token.
func (acc *accounts) restore() {
	stored, err := acc.svc.Stored()
	if err != nil || !stored {
		return
	}
	acc.set(func(a *runtime.Account) { a.Stage = runtime.AccountChecking })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	session, err := acc.svc.Refresh(ctx)
	if err != nil {
		acc.log.Warn("account restore failed", "code", account.CodeOf(err))
		acc.set(func(a *runtime.Account) { *a = runtime.Account{Problem: acc.problem(err)} })
		return
	}
	acc.signedIn(ctx, session)
}

// SignIn opens the browser and waits for the callback.
func (acc *accounts) SignIn() {
	acc.mu.Lock()
	if acc.cancel != nil {
		acc.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	acc.cancel = cancel
	acc.mu.Unlock()
	acc.set(func(a *runtime.Account) { *a = runtime.Account{Stage: runtime.AccountWaiting} })
	go func() {
		defer func() {
			acc.mu.Lock()
			acc.cancel = nil
			acc.mu.Unlock()
			cancel()
		}()
		session, err := acc.svc.SignIn(ctx)
		if err != nil {
			if account.CodeOf(err) != account.CodeCancelled {
				acc.log.Warn("sign-in failed", "code", account.CodeOf(err), "detail", account.DetailOf(err))
			}
			acc.set(func(a *runtime.Account) { *a = runtime.Account{Problem: acc.problem(err)} })
			return
		}
		acc.signedIn(ctx, session)
	}()
}

// CancelSignIn stops a sign-in waiting for the browser.
func (acc *accounts) CancelSignIn() {
	acc.svc.Cancel()
	acc.mu.Lock()
	if acc.cancel != nil {
		acc.cancel()
	}
	acc.mu.Unlock()
}

// SignOut revokes and deletes the refresh token. Local data stays.
func (acc *accounts) SignOut() {
	acc.CancelSignIn()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, err := acc.svc.SignOut(ctx, nil); err != nil {
			acc.log.Warn("sign-out incomplete", "code", account.CodeOf(err))
		}
		acc.set(func(a *runtime.Account) { *a = runtime.Account{} })
	}()
}

func (acc *accounts) signedIn(ctx context.Context, s account.Session) {
	name, email := strings.TrimSpace(s.Profile.Name), strings.TrimSpace(s.Profile.Email)
	acc.set(func(a *runtime.Account) {
		*a = runtime.Account{Stage: runtime.AccountSignedIn, Name: name, Email: email}
	})
	if picture := fetchPicture(ctx, s.Profile.Picture); len(picture) > 0 {
		acc.set(func(a *runtime.Account) {
			if a.Stage == runtime.AccountSignedIn {
				a.Picture = picture
			}
		})
	}
}

// problem is a failure as one sentence in the user's language; a cancel
// is no problem.
func (acc *accounts) problem(err error) string {
	cat := acc.store.Copy()
	switch account.CodeOf(err) {
	case account.CodeCancelled:
		return ""
	case account.CodeTimeout:
		return cat.Text(copy.AccountTimeout)
	case account.CodeRefresh, account.CodeNotSignedIn:
		return cat.Text(copy.AccountExpired)
	}
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) {
		return cat.Text(copy.AccountOffline)
	}
	return cat.Text(copy.AccountFailed)
}

// fetchPicture loads the profile picture: HTTPS only, at most 1 MB.
func fetchPicture(ctx context.Context, raw string) []byte {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPictureBytes+1))
	if err != nil || len(data) > maxPictureBytes {
		return nil
	}
	return data
}

// callbackPage is what the browser shows once it handed the sign-in back.
func callbackPage(cat copy.Catalog) []byte {
	title := cat.Text(copy.AccountCallbackTitle)
	body := cat.Text(copy.AccountCallbackBody)
	return []byte(`<!doctype html><meta charset="utf-8"><title>Orb</title>` +
		`<body style="font:15px -apple-system,sans-serif;display:grid;place-items:center;height:90vh;margin:0;background:#faf8f5;color:#14110f">` +
		`<div style="text-align:center"><h1 style="font-weight:500;font-size:22px">` + htmlEscape(title) + `</h1><p style="color:#6c6660">` + htmlEscape(body) + `</p></div>`)
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// previewAccounts signs in at once as a sample person, so the preview shows
// the avatar menu in both states without a network.
type previewAccounts struct{ store *runtime.Store }

func (p *previewAccounts) SignIn() {
	p.store.Apply(func() {
		p.store.Account = runtime.Account{Stage: runtime.AccountSignedIn, Name: "Alex Rivera", Email: "alex@example.com"}
	})
}

func (p *previewAccounts) CancelSignIn() {}

func (p *previewAccounts) SignOut() { p.store.Apply(func() { p.store.Account = runtime.Account{} }) }
