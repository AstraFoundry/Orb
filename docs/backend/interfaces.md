# Interfaces

The desktop calls `application.Orb` in Go. Its live implementation, [orbclient](../../apps/desktop/infrastructure/orbclient/), carries commands and snapshots over a local WebSocket. The [surface bridge](../frontend/ui-patterns.md#embedded-documents-uisharedshell) has a separate data path.

## Desktop interface boundary

**What does reconnect restore after a listening gesture?** · [Sequence · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
sequenceDiagram
    autonumber
    participant U as UI
    participant S as Store
    participant C as Client
    participant H as Server
    participant E as Engine
    U->>S: Toggle voice
    S->>C: Listen + optional flag
    C->>H: Listen command
    H->>E: Dispatch
    E--)H: Notify state change
    H-->>C: State snapshot
    C-)S: Notify
    S->>C: Read snapshot
    S-->>U: Refresh and redraw
    opt Reconnect with listening requested
        C->>H: Listen only
        H-->>C: Fresh snapshot
    end
```

A connected gesture can request one spoken update. Reconnecting restores the microphone state alone.

[`setListening`](../../apps/desktop/infrastructure/orbclient/facade.go#L19) · [`orbclient/client.go`](../../apps/desktop/infrastructure/orbclient/client.go) · [`TestReturnGestureIsNotReplayedOnReconnect`](../../apps/orbd/internal/server/server_test.go#L55)

The boundary between presentation and application is the Go interface `application.Orb` (`packages/core/application/facade.go`) plus the immutable `application.State` snapshot (`packages/core/application/state.go`):

- **Inbound adapter:** `apps/desktop/ui/shared/runtime.Store` subscribes to `Orb.Subscribe`, coalesces notifications onto MyGo's main thread (`mygo.RunOnMain`), refreshes `Store.State = Orb.Snapshot()`, and invalidates open windows.
- **OS entry points:** `apps/desktop/bootstrap/app.go` binds the macOS menu bar item (`mygo.NewTray`) and global shortcut (`Alt+Space` via `mygo.GlobalShortcut`) to the [explicit listening toggle](../../apps/desktop/ui/shared/runtime/runtime.go). The one-shot briefing invitation applies only to eligible gestures while connected.

## Phase 2 remote boundary (planned)

When a cloud steward or secondary device mounts Orb's local runtime in Phase 2, a transport adapter (for example, WebSocket or RPC) will sit beside `runtime.Store` as another thin consumer of `application.Orb` and `application.Agents`. Keeping all state behind `State` snapshots and all actions on `Orb` avoids leaking native UI or OS process handles into core logic.
