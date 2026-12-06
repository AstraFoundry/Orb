# Public API

In Go, a slice's public API is the set of **exported identifiers** in its package. There is no `index.ts` barrel file; Go's package boundary enforces encapsulation at compile time.

## Conventions

- Export only what callers in higher layers need:
  - `State` — caller-owned UI state struct, when the slice has state (`home.State`, `session.State`, `sidebar.State`, `captions.State`, `composer.State`, `newtask.State`).
  - `Props` — callback and data struct passed into `Render`.
  - `Render` (or `Figure`, `Mark`, `Tile`) — the entry point that draws the slice.
  - `New` and `View` — for window roots (`app.App`, `onboarding.Page`).
- Keep internal layout helpers, icon mappers, formatting helpers, and animation state unexported.
- Do not expose internal sub-packages for other slices to reach into. The one nested package under `shared/runtime` (`shared/runtime/preview`) is a separate test/preview implementation of `application.Orb`, not internal state of `runtime`.
- When adding a new reusable primitive, add it to `ui/shared/kit` rather than exporting a helper from a page or widget.
