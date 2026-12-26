<div align="center">

<img src="docs/images/icon.png" alt="Orb" width="128" />

# Orb

One voice for all your agents. A full-duplex, local-first voice super agent for macOS, built with [MyGo](https://github.com/egoist/mygo) native Go UI.

<p align="center">
  <a href="go.work"><img src="https://img.shields.io/badge/Go-1.27.3-00ADD8?logo=go&logoColor=white" alt="Go 1.27.3" /></a>
  <a href="apps/desktop/go.mod"><img src="https://img.shields.io/badge/MyGo-v0.8.3-4B5563" alt="MyGo v0.8.3" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-AGPL--3.0-6B7280" alt="License: AGPL-3.0" /></a>
</p>

</div>

## Overview

Orb is an AstraFoundry desktop app that gives you one conversational agent to talk to while it drives the coding agents you already run on your Mac.

- **One voice, many hands.** Orb mounts local coding agents (Cursor, Antigravity, Claude Code, Codex, OpenCode, Kimi, Qwen) over the Agent Client Protocol (ACP). It owns session IDs and titles, routes follow-ups to the right session, and reports outcomes aloud.
- **Full duplex.** You can talk over Orb at any time (barge-in). Orb stops speaking without cancelling running ACP sessions, and keeps talking while slow work runs in the background.
- **Skill-ifies sites and apps.** Orb delegates authoring to a mounted coding agent to turn a website or Electron app into a reusable command with a JSON envelope, then runs it without re-exploring the page.
- **Proactive updates.** Home and Goals surface pending decisions and results. Feed has separate reading sources and preferences. Orb speaks only when an item clears its attention policy.
- **Self-configured triggers.** Schedules, session events, URL watches, and path watches run locally with unchanged-content suppression. Triggers Orb creates itself start disabled until you arm them.
- **Borrows configuration.** Orb scans `~/.claude`, `~/.codex`, `~/.cursor`, `~/.gemini`, `~/.config/opencode`, `~/.kimi-code`, and `~/.qwen` to mount existing skills, rules, and MCP servers, moving secrets into the macOS keychain.

Phase 1 runs locally on a single Mac for one user. Cross-device access through a cloud steward is planned for Phase 2.

## Architecture

Both processes run on the Mac. The selected model and agent determine which requests leave the device.

**Which work continues after the window closes?** · [Runtime · `61b87c8`](docs/README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    U["User"] <-->|Voice and keyboard| D["Orb desktop · MyGo"]
    D <-->|Authenticated loopback| R["orbd · resident daemon"]
    R <-->|ACP| A["Local coding agents"]
    R <-->|Configured providers| M["Language and speech models"]
    R <-->|History and goals| S["SQLite and local files"]
```

The host connects to a separate daemon. Its workers can finish tasks while the UI is closed.

[Desktop connection](apps/desktop/bootstrap/core.go) · [Rust daemon](apps/orbd/src/main.rs) · [Go reference](apps/orbd/internal/runtime/engine.go) · [Migration status](docs/backend/rust-orbd.md)

[Explore the architecture diagrams](docs/README.md#architecture-diagrams) · [Follow a voice request](docs/project/architecture.md#fast-talker--slow-thinker-delegation)

## Screenshots

![The stage: the Orb with the sessions it drives as moons, the present exchange, and the feed](docs/images/home-light.jpg)

![The same in dark](docs/images/home-dark.jpg)

![A session opens on its present: the question it waits on, its plan, its last word and the files it changed](docs/images/session.jpg)

![Onboarding: a moon rises for each agent found on the Mac](docs/images/onboarding.jpg)

## Platform support

| Platform | Architecture | Status |
| --- | --- | --- |
| macOS 14+ | Apple silicon (`arm64`) | Native MyGo host and resident daemon. Speech can use local workers or configured providers. |

## Quick start

> [!WARNING]
> This branch builds the Rust development daemon by default. A [local replay](docs/quality/page-action-replay.md) reproduced duplicate and unauthorized window actions. Keep Rust trials in a disposable profile with simulated tools. Use `make preview` for a UI walkthrough, or select the previous Go implementation with `ORBD_IMPL=go`. An existing daemon can still own the profile.

### Prerequisites

- Rust with Cargo, rustfmt and Clippy for the native daemon
- Python 3.11 or later with `aiohttp` and `websockets>=15` for the process tests
- Go 1.27.3 (`go.work` uses `go 1.27.3` with `GOTOOLCHAIN=auto`)
- macOS 14+ on Apple silicon with Apple Command Line Tools
- At least one ACP-capable local coding agent on `PATH` (for real sessions)
- A DeepSeek API key in the macOS keychain (or an OpenAI-compatible endpoint)

### Commands

```sh
make orbd-native  # build the daemon without starting or installing it
make check-orbd   # test Rust, the Go client and local process fixtures
make preview    # run the native interface on the scripted preview Orb (ORB_PREVIEW=1)
make check      # run the daemon checks and vet and test all four Go modules
make snapshots  # render headless UI screenshots to .workspace/snap
```

Other useful targets in [Makefile](Makefile):

```sh
make fresh      # run the preview starting from first-run onboarding
make app        # build and open the development .app bundle (required for macOS microphone TCC)
make build      # build the production .app and .dmg via MyGo
make models     # install on-device speech models (scripts/models.sh, planned)
```

See [Local development](docs/operations/local-dev.md) for environment variables, TCC microphone permission notes, and model paths.

## Repository layout

| Repository path | Responsibility |
| --- | --- |
| `packages/core/` | Go module orb.local/core (std library only) |
| `packages/core/domain/` | Business vocabulary: agents, sessions, turns, feed, triggers, skills, facts, borrowables |
| `packages/core/application/` | UI contract (State, Orb facade), ports, and use cases |
| `apps/desktop/` | Go module orb.local/desktop |
| `apps/desktop/main.go` | Entry point |
| `apps/desktop/mygo.json` | macOS bundle configuration |
| `apps/desktop/bootstrap/` | Composition root: core wiring, windows, menu bar, global shortcut |
| `apps/desktop/infrastructure/` | Audio, voice protection and daemon client |
| `apps/desktop/ui/` | Native MyGo UI in Feature-Sliced Design (app, pages, widgets, features, entities, shared) |
| `apps/orbd/` | Rust daemon in `src/`, Go compatibility packages and rollback executable source |
| `qta/` | Acceptance cases and trial runner |
| `docs/` | Architecture, product, frontend, backend, operations, quality, ADRs, research |
| `scripts/` | Helper scripts |
| `Makefile` | Standard local workflows |
| `go.work` | Go workspace for the four modules |

## Documentation

| Area | Entry points |
| --- | --- |
| Project | [Documentation index](docs/README.md) · [Project overview](docs/project/README.md) · [Product](docs/project/product.md) · [Architecture](docs/project/architecture.md) |
| Guidelines | [Agent guidelines](CLAUDE.md) (symlinked at `AGENTS.md`) |
| Frontend | [FSD overview](docs/frontend/README.md) · [Design system](docs/frontend/design-system.md) · [UI patterns](docs/frontend/ui-patterns.md) |
| Backend | [DDD overview](docs/backend/README.md) · [Backend plan](docs/backend/orb-backend-plan.md) · [Database](docs/backend/database.md) |
| Operations & quality | [Local development](docs/operations/local-dev.md) · [Deployment](docs/operations/deployment.md) · [Testing](docs/quality/testing.md) |
| Decisions & research | [ADRs](docs/decisions/README.md) · [Voice harness](docs/research/voice-harness.md) · [ACP and local agents](docs/research/acp-and-local-agents.md) · [Reference teardown](docs/research/reference-teardown.md) |

## License

Orb is licensed under the GNU Affero General Public License v3.0 only (AGPL-3.0-only). See [LICENSE](LICENSE) and [ADR 008](docs/decisions/008-agpl-license.md).

Bundled third-party components keep their own licenses: Lucide icons (ISC), LobeHub Icons (MIT), and the bundled faces (SIL Open Font License).
