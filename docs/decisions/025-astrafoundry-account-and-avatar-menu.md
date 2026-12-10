# ADR 025: AstraFoundry account sign-in and the avatar menu

## Title

Orb signs in with the user's AstraFoundry account, the one account across AstraFoundry products. The sign-in is ported from Arion. The sidebar keeps Orb, Feed, Goals and Triggers as rows. At its foot is the account: an avatar that opens one menu with the account and the rarely visited pages, Models, Plugins and Settings.

## Status

Accepted

- Amends [ADR 012](012-proactive-offers-feed-approvals-plugins.md) and [ADR 011](011-feed-and-goals-as-separate-sections.md) on the sidebar's rows and the ⌘1–⌘7 order.

## Context

The user asked for two changes:

- **Sidebar.** Keep Triggers among the rows and fold the rest of the foot (Models, Plugins, Settings) into the avatar, which becomes the bottom-left corner.
- **Accounts.** Sign in with the AstraFoundry unified account.

[Arion](~/code/Arion) already signs in to `https://astrafoundry.si`, an OpenID Connect issuer, and its account code is tested and adopted. That code follows RFC 8252: the system browser, PKCE S256, and a one-shot loopback listener on `127.0.0.1`. The refresh token goes in the Keychain and the access token stays in memory (Arion ADR 015 and 040). The platform contracts (`astrafoundry.si/docs/project/platform-contracts.md`) define the issuer, discovery, tokens and clients.

## Decision

1. **Port, don't rewrite** (CLAUDE.md rule 5).
   - **What was copied.** Arion's `internal/account`, `internal/oauthloopback` and `infrastructure/keystore`, at `0a7d3295`, became `apps/desktop/infrastructure/{account,oauthloopback,keystore}`, with their tests.
   - **What Orb changed.** The client (`orb-desktop`), the resource (`https://api.orb.astrafoundry.si`), the scopes (`openid profile email offline_access`), the catalog slug (`orb`) and the Keychain service (`si.astrafoundry.orb`, account `account-refresh-token[/dev]`).
   - **What was left out.** Arion's evidence keys stayed behind. The waitlist and usage-consent code came along unused.
2. **The UI never sees a token.**
   - **State.** `runtime.Store.Account` holds the stage (signed out, checking, waiting, signed in), the name, the email, the picture bytes and the last problem as one sentence.
   - **Actions.** `runtime.Store.Accounts` signs in, cancels and signs out.
   - **Binding.** `bootstrap/account.go` binds the service. It restores a stored sign-in at start and runs everything off the main thread.
   - **Picture.** It fetches the profile picture over HTTPS only, at most 1 MB.
   - **Callback page.** It renders the browser's callback page in the user's language.
   - **Preview.** The preview signs in at once as a sample person.
3. **Nothing needs an account.** While signed out the menu says "Everything works without an account." Signing out revokes and deletes the refresh token and keeps all local data.
4. **The sidebar.**
   - **Rows:** Orb ⌘1, Feed ⌘2, Goals ⌘3, Triggers ⌘4.
   - **The foot** is the avatar (the profile picture, the name's initials, or a person glyph) with the name or "Sign in".
   - **Its menu** holds the account header (with Sign in as the one primary action while signed out, Cancel while the browser waits, the problem in `Danger`), then Models ⌘5, Plugins ⌘6 and Settings ⌘7, then Sign out.
   - **Shortcuts.** While ⌘ is held, the foot shows ⌘ 5 6 7.

## Consequences

- **The platform must register the client.** `orb-desktop` must be registered in `astrafoundry.si` (contracts `CLIENTS`, the seeded client and product `orb`, platform-contracts §2) before a real sign-in succeeds. Until then the issuer refuses the client, and Orb says that sign-in did not finish.
- **No entitlements yet.** Orb uses the account for identity only; no Orb feature depends on an entitlement.
- **Shortcuts moved.** Models, Plugins and Settings moved from ⌘4–⌘6 to ⌘5–⌘7, and Triggers is ⌘4.

## Alternatives considered

- **Write a new OIDC client.** Rejected: Arion's is tested against the same issuer.
- **Keep Models, Plugins and Settings as rows.** Rejected by the user: the foot is the account.
- **A web sign-in inside the app's web view.** Rejected: RFC 8252 requires the system browser, which is also where the user's AstraFoundry session lives.

## References

- Arion ADR 015 (hosted relay account authorization), Arion ADR 040; `~/code/astrafoundry.si/docs/project/platform-contracts.md`.
- RFC 8252, RFC 7636.
