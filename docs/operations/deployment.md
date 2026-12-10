# Deployment

Orb Phase 1 is packaged as a macOS `.app` bundle and `.dmg` using MyGo.

## Bundle configuration (`apps/desktop/mygo.json`)

`apps/desktop/mygo.json` defines the macOS application bundle:

- **Name / slug:** `Orb` / `orb`
- **Bundle identifier:** `si.astrafoundry.orb`
- **Version:** `0.1.0`
- **Output directory:** `apps/desktop/build/`
- **Minimum macOS version:** `14.0`
- **Info.plist entries:**
  - `NSMicrophoneUsageDescription` — explains on-device speech recognition for macOS microphone TCC.
  - `LSApplicationCategoryType` — `public.app-category.developer-tools`.
  - `CFBundleDevelopmentRegion` — `en`, with localizations `["en", "zh-Hans"]`.

App icon source: `apps/desktop/resources/icon.png` (generated from the Orb shader via `make icon`).

## Building the release bundle

```sh
make build
```

Runs `cd apps/desktop && CGO_ENABLED=1 go tool mygo build -platform darwin/arm64`, producing `Orb.app` and `orb-<version>-arm64.dmg` under `apps/desktop/build/`. `make orbd` stamps `mygo.json`'s version into the bundled daemon.

Installing a new bundle does not stop the daemon that is already running. The new app adopts it while a voice session or a task is live, and replaces it once that work has finished. Quitting the window does not stop a current daemon. See [ADR 021](../decisions/021-replace-stale-daemon-when-idle.md).

Clean build artifacts with:

```sh
make clean
```

## Phase 2 remote tunnel security boundary

In Phase 1, `orbd` binds `/ws` (`apps/orbd/internal/server/server.go`), `/surface/...` (`apps/orbd/infrastructure/surface/server.go`), and per-agent `/mcp/<agentID>` endpoints (`apps/orbd/internal/runtime/surface.go`) exclusively to loopback `127.0.0.1` with separate random Bearer tokens and strict origin checks:

- `/ws` requires an empty `Origin` header and enforces a single controlling host lease via `orbd.json` (`0600`).
- `/surface/...` `POST` mutations enforce `sameOrigin` (or loopback transport without an `Origin` header, as used by `FeedBridge` in `apps/desktop/bootstrap/surfaces.go`).
- Each mounted ACP backend receives its own isolated `orb-surface` Bearer token on `/mcp/<agentID>`, separate from the desktop host token.

Any Phase 2 remote companion or cloud tunnel must authenticate callers externally before terminating onto the single-owner lease and must never expose loopback `/surface/...` or `/mcp/...` listeners unauthenticated.

## Code signing and notarization (planned)

Developer ID signing, hardened runtime entitlements, and Apple notarization are planned for a later milestone before public distribution. Phase 1 builds are unsigned local bundles.
