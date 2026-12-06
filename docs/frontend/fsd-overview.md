# FSD overview

Orb uses **Feature-Sliced Design (FSD)** inside `apps/desktop/ui` to organize its native Go + MyGo interface by **scope of change** rather than by technical role.

## Why FSD in Go

- Go packages enforce visibility natively: unexported identifiers stay private to a slice, and exported identifiers form its public API.
- Unidirectional imports prevent circular dependencies — Go itself rejects import cycles, and FSD's layer order keeps dependencies strictly top-down.
- Core state enters the UI at a single boundary (`apps/desktop/ui/shared/runtime`), so pages and widgets stay decoupled from concrete infrastructure packages.

## Layer stack

```text
apps/desktop/ui/
├── app/        # Main window root, router, and global overlays
├── pages/      # Route screens and the onboarding window
├── widgets/    # Self-contained composite blocks (orb, captions, composer, feed, sidebar)
├── features/   # Complete user interactions (newtask)
├── entities/   # Domain presentation helpers (agent, session)
└── shared/     # Theme, typography, kit, copy, icons, assets, runtime
```

Imports point downward only: `app` → `pages` → `widgets` → `features` → `entities` → `shared`.

## Relationship to bootstrap and core

- `apps/desktop/bootstrap` is the composition root outside `ui/`. It registers bundled fonts (`typography.Register`), builds `runtime.Store` around `application.Orb`, and mounts `ui/app.App` or `ui/pages/onboarding.Page` into `mygo.Window`.
- UI packages may import `orb.local/core/domain` and `orb.local/core/application` for read-only snapshot types and enums. They invoke actions only through `*runtime.Store` (`store.Orb.*`), never by importing `apps/desktop/infrastructure/*`.
