# ADR 026: Orb's domains, its center (API gateway) and the account gateway

## Title

Orb has three hosts on the web:

- `orb.astrafoundry.si`: a static product site.
- `api.orb.astrafoundry.si`: Orb's center, one origin that routes to Orb's own services.
- `astrafoundry.si`: the only account gateway, the OIDC issuer shared by every AstraFoundry product.

Orb runs no auth server of its own and never shares a session cookie across hosts. This follows Arion's site and center.

## Status

Proposed

## Context

- **The site.** Orb will use `orb.astrafoundry.si` as its own site.
- **The account.** Orb signs in with the AstraFoundry account (ADR 025): the public client `orb-desktop` and the resource `https://api.orb.astrafoundry.si`.
- **Arion's split.** Arion has already settled the same split, and the platform depends on it:
  - Arion ADR 016: `arion.astrafoundry.si` is a static Next.js export on Cloudflare Workers. It never reads sessions; sign-in links to `astrafoundry.si`.
  - `deploy/center`: `api.arion.astrafoundry.si` is one Caddy origin. It routes `/v1/updates|releases|downloads/*` to `services/updates` and `/v1/sync/*` and `/v1/security-events` to `services/sync`. The sync relay has its own PostgreSQL and verifies tokens with an `oidc` gate against the platform's JWKS.
  - astrafoundry.si ADR 002: the issuer is fixed at `https://astrafoundry.si`. Its session cookie is host-only, with no `Domain=.astrafoundry.si`. Products integrate only through OIDC and keep their own sessions.
  - astrafoundry.si ADR 012: staff publish release channels into a product's bucket. The product's center serves them; the platform never proxies downloads.
- **Orb needs no server today.** Models run on the user's own keys through Republic, in the daemon on the Mac. Goals, the Feed and memory are local. What Orb will need from a server is:
  - updates;
  - the account's lifecycle (deletion, disabling, revoked sessions);
  - later: reaching the Mac from a phone, receiving webhooks for triggers, and push.

## Decision

1. **`orb.astrafoundry.si`: the static site.** It is `apps/site` in this repository, a Next.js static export on Cloudflare Workers that uses `@astrafoundry/design`, as Arion ADR 016 does.
   - It never reads sessions or cookies and never calls account APIs.
   - "Sign in" and "Account" link to `astrafoundry.si`; downloads link to the center's `/v1/downloads/*`.
   - Its copy is in en, zh and ja.
2. **`api.orb.astrafoundry.si`: the center, Orb's API gateway.** It is `deploy/center`: one Compose stack with Caddy (TLS, path routing, security headers, and a 404 for any other path) in front of Orb's services, each owning its path prefix under `/v1`. It holds no user content.

   | Path | Service | When |
   | --- | --- | --- |
   | `/v1/updates/*`, `/v1/releases/*`, `/v1/downloads/*` | `updates`, ported from Arion `services/updates`. It reads the release bucket the platform publishes (platform ADR 012) with a read-only token. | First, with the first signed release |
   | `/v1/security-events` | `center`: the RFC 8935 receiver for the platform's security events. It verifies them with the same JWKS and acts on the account links it keeps. | With the first service that keeps per-account state |
   | `/v1/relay/*` | `center`: phone-to-Mac relay for Remote Control | When that feature exists |
   | `/v1/hooks/*` | `center`: inbound webhooks for triggers, forwarded to the user's Mac over the relay | When that feature exists |
   | `/healthz` | Caddy | Always |

   - **Two services.** `updates` stays its own service, as in Arion, because it is stateless and public. Everything that needs an account is one Go service, `services/center`. It is DDD-layered like `orbd`, with its own PostgreSQL that is never the platform's, and is split further only when a part needs its own scaling or lifecycle.
   - **Where tokens are checked.** In the service, not in Caddy. `services/center` ports Arion's `oidc` `AccountGate` (`services/sync/infrastructure/oidc`). It:
     - checks that a `typ: at+jwt` token is signed with the issuer's JWKS, taking `alg` from the key (never `none` or HMAC);
     - checks `iss = https://astrafoundry.si`, `aud ∋ https://api.orb.astrafoundry.si` and `exp`, and any entitlement the route needs from `ent`;
     - maps `(iss, sub)` to an account link created on the first authorized request.

     Caddy only routes, so no gateway plugin holds keys and a misrouted request still meets the check.
   - **Device proof.** Anything that reaches a user's Mac (relay, hooks) needs the paired Mac's own device credential as well as the bearer token, as Arion's sync relay does, so that a stolen token alone reaches nothing.
3. **`astrafoundry.si`: the only account gateway.** Orb adds clients and a product there and builds no auth server.
   - **`orb-desktop`** (public): authorization code with PKCE S256 and refresh tokens; redirects to `http://127.0.0.1:{port}/callback`; scopes `openid profile email offline_access`; audience `https://api.orb.astrafoundry.si`; trusted, so consent is skipped. Already used by ADR 025.
   - **`orb-center`** (confidential): `client_credentials` with `client_secret_basic`; scope `entitlements:introspect`; it receives security events at `https://api.orb.astrafoundry.si/v1/security-events`.
   - **Product `orb`** in the catalog.
   - **Release store** for `orb` in Admin › Releases.
   - **Entitlement keys.** Keys follow `orb.<capability>`, and none exists until a paid or limited feature needs one (for example `orb.relay`, or `orb.models.hosted` if Orb ever hosts models). The desktop decodes `ent` only to show the state; the center decides.
   - **Waitlists.** A waitlist per capability uses the platform's generic waitlists (platform ADR 004).
4. **Cookies and sessions.** No host shares the platform's session.
   - The site has none.
   - The center is token-only, with no cookies.
   - A future web app for Orb would get its own host (`app.orb.astrafoundry.si`), its own confidential web client and its own host-only session, as Lyra Cloud does.
5. **The desktop's endpoints.** They come from one center profile: `ORB_CENTER_URL`, default `https://api.orb.astrafoundry.si`. The issuer comes from discovery. A self-hosted center changes the profile, not the code.

## Consequences

- The platform needs one change before a real sign-in works: register `orb-desktop` and `orb-center` and seed the product `orb` (contracts `CLIENTS`, `platform-seed.ts`, which today derives the product from the `arion`/`lyra` prefix, and platform-contracts §2).
- **Deploys.**
  - Each part deploys apart from the others: the site on Cloudflare, the center as its own Compose stack, the platform unchanged.
  - The center can be self-hosted, and an `oidc` gate pointed at another issuer keeps working, because links are `(iss, sub)`.
- **Order of work.** Updates come first and need no account. Account-aware routes wait until a feature needs them, so the center starts small.
- **Two token checks.** If the center later splits into more services, each verifies tokens with the same shared gate package, not a gateway-side check.

## Alternatives considered

- **Verify JWTs in Caddy with a plugin.** It puts key handling in the proxy, needs a custom Caddy build, and services would trust headers that a misroute could forge. Arion verifies in the service.
- **An Orb-specific auth server, or Orb pages on `astrafoundry.si`.** It duplicates the issuer. Accounts would no longer be one across products, contrary to platform ADR 002.
- **A `.astrafoundry.si` cookie so the site knows who is signed in.** Rejected by platform ADR 002.
- **Serving the API from `orb.astrafoundry.si/api`.** It couples a static, cache-heavy site to a stateful service, and it puts the API on a host whose cookies and CSP serve marketing pages. Arion keeps `api.` separate.
- **Hosting model inference in the center from day one.** Orb runs models on the user's own keys. A hosted model relay is a billed product with its own entitlement, and is decided when it is wanted.

## References

- [ADR 025](025-astrafoundry-account-and-avatar-menu.md), [ADR 015](015-model-providers-through-republic.md).
- Arion: ADR 015 (hosted relay authorization), ADR 016 (marketing site), `deploy/center`, `services/updates`, `services/sync/infrastructure/oidc`.
- astrafoundry.si: ADR 002 (issuer and cookie boundary), ADR 004 (waitlists), ADR 005 (security event push), ADR 012 (release channels), `docs/project/platform-contracts.md`.
