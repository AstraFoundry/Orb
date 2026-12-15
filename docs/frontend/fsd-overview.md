# FSD overview

Orb uses **Feature-Sliced Design (FSD)** inside `apps/desktop/ui` to organize its native Go + MyGo interface by **scope of change** rather than by technical role.

## Why FSD in Go

- Go packages enforce visibility natively: unexported identifiers stay private to a slice, and exported identifiers form its public API.
- Go rejects package cycles. FSD adds a convention for which layers may import one another.
- Core state enters the UI at a single boundary (`apps/desktop/ui/shared/runtime`), so pages and widgets stay decoupled from concrete infrastructure packages.

## Layer stack

**Which UI layers import one another?** · [Imports · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart LR
    A["app"] -->|imports| P["pages"]
    A -->|imports| W["widgets"]
    A -->|imports| E["entities"]
    P -->|imports| W
    P -->|imports| F["features"]
    P -->|imports| E
    W -->|imports| E
    F -->|imports| S["shared"]
    E -->|imports| S
```

Pages use both widgets and features. This slice omits direct shortcuts to shared from app, pages and widgets.

[`app/app.go`](../../apps/desktop/ui/app/app.go) · [`home/home.go`](../../apps/desktop/ui/pages/home/home.go) · [`voicepill/voicepill.go`](../../apps/desktop/ui/widgets/voicepill/voicepill.go)

The [layer rules](import-rules.md) call for independent peer slices. One current exception is visible below the layer level. `widgets/voicepill` imports `widgets/captions` and `widgets/orb`. The graph collapses these three packages into `widgets`. The exception does not change the rule.

| Layer under `apps/desktop/ui/` | Responsibility |
| --- | --- |
| `app/` | Main window root, router, and global overlays |
| `pages/` | Route screens and the onboarding window |
| `widgets/` | Self-contained composite blocks (orb, captions, composer, board, sidebar) |
| `features/` | Complete user interactions (brain, search, speechsetup) |
| `entities/` | Domain presentation helpers (agent, goal, plugin, session) |
| `shared/` | Theme, typography, kit, copy, icons, assets, runtime |

The intended layer order is `app` → `pages` → `widgets` → `features` → `entities` → `shared`.

## Relationship to bootstrap and core

**How does preview reuse the real UI?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    B["Desktop bootstrap"] -->|opens| W["MyGo window"]
    B -->|creates| S["runtime.Store"]
    W -->|mounts| U["App or onboarding page"]
    U -->|User action| S
    S -->|invokes| O["application.Orb"]
    O -->|Live| C["orbclient"]
    O -->|Scripted| P["Preview"]
    O -.->|Snapshot change| S
    S -.->|Invalidate on main thread| W
```

Bootstrap supplies a live or scripted facade. Both feed the same store and redraw path.

[`bootstrap/app.go`](../../apps/desktop/bootstrap/app.go) · [`runtime/runtime.go`](../../apps/desktop/ui/shared/runtime/runtime.go)

Here arrows describe composition and updates. [Transport details](../backend/interfaces.md#desktop-interface-boundary) start at the live client.

- `apps/desktop/bootstrap` is the composition root outside `ui/`. It registers bundled fonts (`typography.Register`), builds `runtime.Store` around `application.Orb`, and mounts `ui/app.App` or `ui/pages/onboarding.Page` into `mygo.Window`.
- UI packages may import `orb.local/core/domain` and `orb.local/core/application` for read-only snapshot types and enums. They invoke actions only through `*runtime.Store` (`store.Orb.*`), never by importing `apps/desktop/infrastructure/*`.
