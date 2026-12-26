# 064. Build the resident daemon in Rust

## Status

Proposed. This is a development migration. Release qualification remains with the external owner.

## Context

The desktop uses the protocol in `packages/core/protocol`. Discovery, the control lease, microphone transport, host actions and durable state persist across upgrades. Desktop infrastructure and QTA also import Go packages from the orbd module. Removing the module in the same change would break these clients and remove the reference implementation for interoperability checks.

## Decision

Build `apps/orbd/Cargo.toml` with a locked dependency graph. The resulting native process owns the listener, its owner lock, the ACP peers, plugin processes, scheduler and recovery. No Go binary or Go shared library participates in that runtime. Keep the existing Go sources for the packages that consumers import, compatibility tests, and explicit rollback. Reuse the eleven numbered migration files verbatim. Keep native UI and machine permissions in the host.

| Boundary | Rust implementation | Evidence available locally |
| --- | --- | --- |
| Process | `src/main.rs` | Private discovery, competing processes, restart and idle retirement |
| Transport | `src/server` | Go desktop client, lease, host actions, microphone and playback protocols |
| Runtime | `src/runtime` | Settings, mounted workers, request-bound permissions, worktrees, foreground and background lifetimes, private memory and scheduler |
| Voice | `src/voice` | Provider streams, capture, cancellation, typed and native turns, desktop operation review |
| Storage | `src/store` | SQLite handoff in both directions and upgrade from schema 002 |
| Surfaces | `src/surface` | Owner-scoped boards, revision conflicts, comments, HTTP, reader and per-agent MCP |
| Plugins | `src/plugins` | Manifest validation, generations, approved permissions, view actions and rollback |

For pending ACP permissions, the host answer must identify the live session, request and choice. A tool result cannot approve a pending request. Cancelling a turn invalidates the pending decision. Use a new user request to start the operation again.

The page tool path has a separate authorization gap. A live user turn and an available control can still lead to an unwanted write. The [page action replay](../quality/page-action-replay.md) reproduced this with a quoted example and an explicit refusal. Keep trials on isolated hosts until the release owner has reviewed the remaining risks.

## Consequences

A Go client can talk directly to the new process. The developer can build the prior daemon with `make orbd ORBD_IMPL=go`. Close the current owner before opening the same directory with another implementation. Use a disposable directory or a backup of a closed directory for a trial.

The operating system and production provider matrix still require separate verification. Keep compatibility code while other modules depend on it. A successful Linux build gives no evidence about Apple microphone attribution, signing, Keychain prompts or native speech playback. See the [migration record](../backend/rust-orbd.md) for known gaps.

## Alternatives considered

A Go subprocess behind a new command would preserve two resident control paths. A binding to the old implementation would keep a second runtime in the critical path. Deleting the previous Go module would change the desktop and quality framework as part of the experiment. The independent executable keeps behavioral comparisons and rollback practical.

## References

- [Local development](../operations/local-dev.md)
- [Desktop input delivery](063-desktop-input-evidence.md)
- [Task evidence](058-task-evidence.md)
- [Orb user interface contract](../../packages/core/protocol/command.go)
