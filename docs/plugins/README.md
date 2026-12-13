# Plugins

Everything Orb can change about itself is a plugin ([ADR 031](../decisions/031-plugins-everything-orb-can-change.md)).

- [`spec.md`](spec.md): the Orb Plugin Spec v1: folder, manifest, contribution points, permissions, built-in plugins,
  lifecycle and hot swap, compatibility with other harnesses.
- [`ui-contract.md`](ui-contract.md): the micro-frontend contract: Orb View v1, view sources, web entries and the
  `orb-bridge/1` bridge, `<widget>` blocks, page tools and themes.
- [`self-improvement.md`](self-improvement.md): how Orb writes, checks, evaluates, proposes, ships, watches and rolls
  back changes to itself, and what it never changes.

Research behind these: [plugin harnesses](../research/plugin-harnesses.md) and
[RSI and harness optimization](../research/rsi-and-harness-optimization.md).

Code map:

| Layer | Package |
| --- | --- |
| Vocabulary shown to the window | `packages/core/domain/plugin.go`, `packages/core/domain/view.go` |
| Manifest, check, scopes, slots, patches, generations, compatibility imports | `packages/core/plugin`, `packages/core/jsonschema` |
| `<widget>` blocks in goals and posts | `packages/core/surface` (`ValidateOptions.Widgets`, `WritingSpecWithWidgets`) |
| Host: loader, watcher, hot swap, connectors, hooks, views, web entries, evals | `apps/orbd/infrastructure/plugins`, `apps/orbd/internal/runtime` |
| Self-improvement: drafts, `orb_plugin_*` tools, frozen suite, gate, policy, signals, watch and rollback | `apps/orbd/infrastructure/plugins` (`drafts.go`, `evalrun.go`, `frozen.go`, `improve.go`, `signals.go`), `packages/core/plugin` (`bullets.go`, `policy.go`) |
| Example plugins that install, check clean and stage | `examples/plugins` (`focus-timer`, `brief-replies`, `shell-guard`) |
| Window: Plugins page (list, detail, settings form, history) | `apps/desktop/ui/pages/plugins` |
| Window: Orb View renderer, plugin tiles, web entries | `apps/desktop/ui/entities/plugin` |
| Window: slots | `apps/desktop/ui/widgets/board` (`home.board`), `apps/desktop/ui/pages/xpage` (`page`), `apps/desktop/ui/widgets/sidebar` |
| Window: toasts with Undo, sub-pages | `apps/desktop/ui/shared/kit` (`Toasts`, `SubPage`) |
| Web: plugin host page and widget frames, both speaking `orb-bridge/1` | `apps/desktop/ui/pages/feed/shell` (`plugin.html`, `plugin.js`, `render.js`) |
| Bridge services | `apps/desktop/bootstrap/plugins.go` (`PluginBridge`), `apps/desktop/bootstrap/feed.go` (`FeedBridge.Widget`, `WidgetAction`) |
| Scripted plugins for previews and snapshots | `apps/desktop/ui/shared/runtime/preview/plugins.go` |
