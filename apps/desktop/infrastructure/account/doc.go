// Package account is Orb's AstraFoundry account: signing in through the
// browser and signing out (ADR 025). It is ported from Arion
// (apps/desktop/internal/account at 0a7d3295) and keeps its behavior and
// tests; Orb changes only the client, resource and scopes.
//
// It is an OIDC public client (RFC 8252): one in-flight sign-in, a one-shot
// listener on 127.0.0.1 with a random port, PKCE S256, and the system browser.
// The access token stays in memory. The refresh token is written only through
// RefreshTokenStore, which the composition root binds to the Keychain.
// Sign-out revokes that refresh token and deletes only that item.
//
// Constructing a Service does not dial the issuer. The UI must not import
// this package: it reads runtime.Store.Account and calls its actions.
package account
