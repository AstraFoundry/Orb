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

> [!WARNING]
> This branch selects the Rust development build by default. The [migration record](../backend/rust-orbd.md) lists open safety and platform checks. Keep distribution on hold pending independent review. `make build ORBD_IMPL=go` selects the previous daemon for a comparison build.

**How does the daemon get into the release?** · [Build · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    V["mygo.json version"] -->|version| O["make orbd"]
    O -->|build daemon| D["Bundled darwin-arm64 daemon"]
    H["Desktop sources and assets"] -->|bundle inputs| M["MyGo build"]
    D -->|embed| M
    U["make auv"] -->|verify SHA-256| R["AUV 0.0.44 and Apache license"]
    R -->|embed| M
    M -->|package| A["Orb.app"]
    M -->|assemble| I["Distribution DMG"]
```

Both `make app` and `make build` stage the daemon and [AUV](../../scripts/stage-auv.sh). The first build downloads the pinned Apple silicon executable archive and license. Subsequent builds verify the local files before reuse. MyGo packages the driver at `Contents/Resources/auv` alongside `orbd` and `auv-LICENSE`. A packaged app requires its own executable and ignores other copies on the system.

[`Makefile`](../../Makefile) · [`desktop/mygo.json`](../../apps/desktop/mygo.json)

The [Makefile](../../Makefile) builds the daemon before packaging the desktop. The daemon records its own binary identity when it starts.

```sh
make build
```

Runs `cd apps/desktop && CGO_ENABLED=1 go tool mygo build -platform darwin/arm64`, producing `Orb.app` and `orb-<version>-arm64.dmg` under `apps/desktop/build/`. `make orbd` stamps the version from `mygo.json` into the Rust daemon using `ORB_BUILD_VERSION`. The bundle staging step runs on Apple silicon. Use `ORBD_IMPL=go` for an explicit rollback build. See [ADR 064](../decisions/064-rust-daemon.md) for release caveats.

Installing a new bundle does not stop the daemon that is already running. The new app adopts it while a voice session or a task is live, and replaces it once that work has finished. Quitting the window does not stop a current daemon. See [ADR 021](../decisions/021-replace-stale-daemon-when-idle.md).

A task waiting for approval can keep the earlier executable resident. To test a specific bundle after finishing the work, quit Orb, run [`make stop-orbd`](local-dev.md#stopping-orbd) and launch the intended bundle. The manual command can interrupt pending work and preserves the data directory.

Clean build artifacts with:

```sh
make clean
```

## Daemon adoption and replacement

**When can an installed bundle replace a daemon?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    D["Discover local endpoint"] -->|read endpoint| E{"Running daemon?"}
    E -->|No| S["Start daemon"]
    E -->|Yes| P{"Replaceable?"}
    P -->|No| A["Adopt existing daemon"]
    P -->|Yes| R["Request shutdown if idle"]
    R -->|Busy| A
    R -->|Idle and exited| S
    A -->|attach| C["Connect and fetch state"]
    S -->|attach| C
```

The packaged host checks the running binary. A busy daemon can continue processing work until idle.

[`retireLive`](../../apps/desktop/infrastructure/orbclient/recycle.go#L37) · [`orbclient/recycle_test.go`](../../apps/desktop/infrastructure/orbclient/recycle_test.go)

Only a packaged host with a stale daemon can request replacement. The daemon checks for live tasks and voice sessions before retiring. See [the replacement rules](../decisions/021-replace-stale-daemon-when-idle.md) for legacy and incomplete stamps.

## Phase 2 remote tunnel security boundary

**Which connections exist today and which are planned?** · [Proposal · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    subgraph Future["Planned · outside the Mac"]
        C["Remote companion"] -.->|proposed login| T["Authenticated tunnel"]
    end
    subgraph Mac["Current · loopback listeners"]
        H["Desktop host"] -->|Host credential| W["/ws and /surface/"]
        A["Mounted ACP agent"] -->|Agent credential| M["/mcp/{agentID}"]
    end
    T -.->|Proposed host access| W
```

Host and agent credentials have distinct scopes. Remote termination is a design proposal with no deployed route shown here.

[`ServeHTTP`](../../apps/orbd/internal/server/server.go#L67) · [`runtime/surface.go`](../../apps/orbd/internal/runtime/surface.go)

Solid edges are local connections. Dashed edges show the proposed remote extension. The agent endpoint is local to its assigned agent.

The Go reference and the [Rust server](../../apps/orbd/src/server/socket.rs) bind `/orb` (`apps/orbd/internal/server/server.go`), `/surface/...` (`apps/orbd/infrastructure/surface/server.go`), and per-agent `/mcp/<agentID>` endpoints (`apps/orbd/internal/runtime/surface.go`) exclusively to loopback `127.0.0.1` with separate random Bearer tokens and strict origin checks:

- `/orb` requires an empty `Origin` header and enforces a single controlling host lease via `orbd.json` (`0600`).
- `/surface/...` `POST` mutations enforce `sameOrigin` (or loopback transport without an `Origin` header, as used by `FeedBridge` in `apps/desktop/bootstrap/surfaces.go`).
- Each mounted ACP backend receives its own isolated `orb-surface` Bearer token on `/mcp/<agentID>`, separate from the desktop host token.

Any Phase 2 remote companion or cloud tunnel must authenticate callers externally before terminating onto the single-owner lease and must never expose loopback `/surface/...` or `/mcp/...` listeners unauthenticated.

## Code signing and notarization (planned)

Developer ID signing, hardened runtime entitlements, and Apple notarization are planned for a later milestone before public distribution. Phase 1 builds are unsigned local bundles.
