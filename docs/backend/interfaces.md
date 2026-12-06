# Interfaces

In a web backend, the `interfaces` layer holds HTTP controllers, middleware, and DTO mappers. Orb Phase 1 is a single-process native desktop app, so there is no HTTP server or REST API between frontend and backend.

## Phase 1 interface boundary

The boundary between presentation and application is the Go interface `application.Orb` (`packages/core/application/facade.go`) plus the immutable `application.State` snapshot (`packages/core/application/state.go`):

- **Inbound adapter:** `apps/desktop/ui/shared/runtime.Store` subscribes to `Orb.Subscribe`, coalesces notifications onto MyGo's main thread (`mygo.RunOnMain`), refreshes `Store.State = Orb.Snapshot()`, and invalidates open windows.
- **OS entry points:** `apps/desktop/bootstrap/app.go` binds the macOS menu bar item (`mygo.NewTray`) and global shortcut (`Alt+Space` via `mygo.GlobalShortcut`) to `Orb.Listen`.

## Phase 2 remote boundary (planned)

When a cloud steward or secondary device mounts Orb's local runtime in Phase 2, a transport adapter (for example, WebSocket or RPC) will sit beside `runtime.Store` as another thin consumer of `application.Orb` and `application.Agents`. Keeping all state behind `State` snapshots and all actions on `Orb` avoids leaking native UI or OS process handles into core logic.
