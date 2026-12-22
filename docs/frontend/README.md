# Frontend

Orb's desktop interface is a native GPU-drawn Go application built with [MyGo](https://github.com/egoist/mygo) (`v0.8.3`) and Sunbeam (`github.com/AstraFoundry/design/packages/mygo/sunbeam`), organized with **Feature-Sliced Design (FSD)** under `apps/desktop/ui`. Under [ADR 009](../decisions/009-microfrontend-surfaces-and-goals.md), the `/feed` route hosts an embedded `*mygo.WebView` (`apps/desktop/ui/pages/feed/shell`, bridged to `orbd` via `FeedBridge` in `apps/desktop/bootstrap/feed.go`) while `ui/pages/feed` provides a native MyGo fallback for headless tests and `make snapshots`.

Plugins (ADR 031) reach the window through the same contract: `State.Views` puts native Orb View trees on Home's board,
on pages at `/x/<plugin>/<view>` and on a plugin's own page, drawn by `ui/entities/plugin`; web entries run in
sandboxed frames hosted by the shell (`plugin.html`, and `<widget>` blocks in `render.js`) that speak `orb-bridge/1`.
See [docs/plugins/ui-contract.md](../plugins/ui-contract.md).

`apps/desktop/ui/**` is owned exclusively by the lead. Backend and documentation agents must never edit files in this tree.

## Documents

- [`fsd-overview.md`](fsd-overview.md) — why FSD is used in Go + MyGo and how layers map to packages.
- [`layers.md`](layers.md) — responsibilities and current packages in `app`, `pages`, `widgets`, `features`, `entities`, and `shared`.
- [`slices.md`](slices.md) — how UI code is split into Go packages (slices).
- [`segments.md`](segments.md) — how responsibilities inside a Go slice are organized.
- [`import-rules.md`](import-rules.md) — downward import rules and allowed core imports.
- [`public-api.md`](public-api.md) — Go package exports as slice public APIs.
- [`design-system.md`](design-system.md) — Sunbeam in Orb: tokens, yellow discipline, flat vs raised materials, bundled fonts, motion, and the Orb figure.
- [`ui-patterns.md`](ui-patterns.md) — copy rules, status marks, empty notes, feed cards, session timelines, and onboarding anatomy.
- [`settings-ia.md`](settings-ia.md) — Settings sidebar-replacement directory structure, Muse.app comparison, CJK-aware search, and shortcut contracts.

## Quick start

1. Read [`layers.md`](layers.md) and [`import-rules.md`](import-rules.md) to see where code belongs and what it may import.
2. Read [`design-system.md`](design-system.md) before introducing any surface, color, font, or motion.
3. Read [`ui-patterns.md`](ui-patterns.md) before adding copy or composing a page.

## Reading and work

`pages/feed` and `pages/goals` have separate native state and tools. `shared/shell/reader.html` and `shared/shell/index.html` are the embedded entry points. The separate reader and work bridges call shared/runtime. Small previews arrive with the list. The higher resolution asset replaces only decoded content in a reserved box. The first story leads at 16:9, with smaller 4:3 image slots below it. Reader labels and board actions use shared/copy/products.go. A session belongs to a Goal. A story is addressed by its stable story ID.
