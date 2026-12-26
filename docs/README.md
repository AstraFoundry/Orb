# Documentation

This directory is the source of truth for how Orb is designed, built, tested, and operated.

## Domain map

For a visual tour, start with the [architecture diagrams](#architecture-diagrams).

- [`project/`](project/README.md) — overview, product specification, and system architecture.
- [`frontend/`](frontend/README.md) — Go + MyGo Feature-Sliced Design (FSD), Sunbeam design system, and UI patterns.
- [`backend/`](backend/README.md) — [Rust daemon migration](backend/rust-orbd.md), Go domain model, ports, persistence and logging.
- [`operations/`](operations/README.md) — local development, environment variables, TCC permissions, and packaging.
- [`quality/`](quality/README.md) — testing strategy, snapshots, integration gates, and code review.
- [`plugins/`](plugins/README.md) — the plugin spec, the micro-frontend UI contract, and how Orb improves itself.
- [`decisions/`](decisions/README.md) — architecture decision records (ADRs).
- [`research/`](research/_brief.md) — primary research notes on voice harnesses, ACP agents, and reference teardowns.
  - [Evaluating harness changes](research/evaluating-harness-changes.md) connects the [experiment protocol](quality/bounded-harness-experiment.md) to a [rejected candidate](quality/page-action-replay.md).
  - [Computer use on macOS](research/computer-use-harness.md) compares how desktop agents identify a target, check outcomes and handle focus.
  - [Conversation repair](research/conversation-repair.md) examines how Orb can preserve a correction across failed actions and interrupted speech.

## Architecture diagrams

Start with the [product overview](../README.md#architecture) and [process boundaries](project/architecture.md#context-diagram). Follow a row to trace one path through the code. Each figure lives beside the behavior it describes.

| Question | Diagrams |
| --- | --- |
| What runs where? | [Go modules](project/architecture.md#module-and-layer-stack) · [Imports](backend/README.md#dependency-rule) · [Runtime state](backend/application.md#live-state-projection) · [Client and daemon](backend/interfaces.md#desktop-interface-boundary) |
| How does a voice turn work? | [Local protection](project/product.md#voice-protection) · [Native and cascade](project/architecture.md#settled-policy-native-realtime-with-local-cascade-fallback) · [Providers](backend/infrastructure.md#language-models) · [Playback receipts](project/architecture.md#turn-arbitration-barge-in-and-delivery-receipts) · [Interruption](project/architecture.md#interruption-policy) |
| How does Orb delegate work? | [Foreground and background](project/architecture.md#fast-talker--slow-thinker-delegation) · [Goal ownership](backend/domain.md#goal-ownership) · [Branch isolation](project/architecture.md#branch-allocation) · [ACP exchange](backend/api-conventions.md#acp-wire-conventions-infrastructureacp) · [Permissions](project/product.md#permissions-policy) |
| What survives a restart? | [Persistence](backend/database.md#engine-and-location) · [Board journal](backend/database.md#board-journal) · [Recovery](project/architecture.md#recovery-after-restart) · [Recall and memory](project/architecture.md#orb-only-sqlite-fts5-context-index-and-memory) |
| When does Orb act or speak? | [Triggers and Lookout](project/product.md#self-configured-triggers-and-lookout-patrol) · [Return briefing](project/product.md#returning-to-a-goal) |
| How do work and reading differ? | [Goal and Feed paths](project/architecture.md#goal-and-feed-micro-frontend-surface-adr-009) · [Writing and validation](project/architecture.md#surface-authoring-and-validation) · [Reader publication](project/product.md#editorial-feed) · [WebViews](frontend/ui-patterns.md#embedded-documents-uisharedshell) |
| How does Orb choose a view or mark? | [Intent audit and Skydive evidence](research/orb-intent-audit.md) · [Visual context decision](decisions/039-model-visual-context.md) · [Progressive ink](decisions/040-progressive-display-ink.md) |
| How does Feed adapt over time? | [Preference flow](decisions/034-feed-preferences.md#which-preferences-reach-the-next-edition) · [Research](research/feed-preference-memory.md) · [Ablation results](quality/feed-preferences.md) |
| How does the desktop work? | [FSD layers](frontend/fsd-overview.md#layer-stack) · [Bootstrap](frontend/fsd-overview.md#relationship-to-bootstrap-and-core) · [Theme tokens](frontend/design-system.md#tokens-uisharedtheme) · [Onboarding](frontend/ui-patterns.md#onboarding-anatomy-uipagesonboarding) · [Page tools](frontend/ui-patterns.md#page-tools-adr-013) |
| How does Orb use external accounts and tools? | [Sign-in](backend/infrastructure.md#desktop-sign-in) · [Borrowing](backend/infrastructure.md#borrowed-configuration) · [Command skills](backend/api-conventions.md#skill-script-json-envelope-infrastructureskills) |
| How do plugins change Orb? | [Host and contributions](project/architecture.md#plugins-everything-orb-can-change-about-itself-adr-031) · [Staging](plugins/spec.md#8-lifecycle-and-hot-swap) · [Frame bridge](plugins/ui-contract.md#33-the-bridge-orb-bridge1) · [Evaluation and rollback](plugins/self-improvement.md#1-the-loop) |
| How is Orb distributed? | [Packaging](operations/deployment.md#building-the-release-bundle) · [Daemon replacement](operations/deployment.md#daemon-adoption-and-replacement) · [Planned remote access](operations/deployment.md#phase-2-remote-tunnel-security-boundary) |
| What does each test measure? | [Test boundaries](quality/README.md#test-boundaries) · [First-use trials](quality/orbtrial/README.md#boundary-of-the-experiment) |

### Reading and refreshing diagrams

Unless labeled with a later ADR, the diagrams describe [Orb at `61b87c8`](https://github.com/AstraFoundry/Orb/tree/61b87c8fc194872044086925a24d701f8296c747) for contributors tracing the desktop, daemon and shared contracts. The trial diagram describes the experiment documented on its page. The [AstraFoundry visualization guide](https://github.com/AstraFoundry/skills/blob/3984293c66ed32dd9147c963b3aef3657466c8d0/skills/code-visualization/SKILL.md) informed the choice of Mermaid, scope and evidence.

- **Imports, domain, storage and schema** show static relationships. Import arrows point from consumer to dependency. Cylinders denote stores or tables. A schema edge names a logical key and does not imply an enforced foreign key.
- **Runtime, data flow and sequence** follow selected code paths. These are source readings, not measured traces. A diamond marks a decision. Dashed flow links carry the annotated optional relationship or notification. Sequence arrows with open heads indicate asynchronous messages. Unshown retries and provider internals are outside the scope of each example.
- **Proposal** distinguishes future connections from deployed listeners. **Build**, **test coverage** and **trial design** describe the named workflow. The source links below each diagram point to the checkout being read. Use the revision link above to compare a later change.

To refresh the import views, run the following from the workspace root using the same build context as the original inventory (Go 1.27.3, Linux amd64 with `orbqta` enabled).

```sh
go list -tags orbqta -f '{{.ImportPath}} {{join .Imports " "}}' \
  ./apps/desktop/... ./apps/orbd/... ./packages/core/... ./qta/...
```

Use direct `orb.local/` imports, group by module or desktop UI layer, and keep the package names when investigating cycles. This excludes external libraries, test files, vendored dependencies and build output. The module map includes QTA. The UI map collapses internal edges and omits the shared shortcuts listed in its caption. For the Mac inventory, prefix the same command with `GOOS=darwin GOARCH=arm64 CGO_ENABLED=1`. Both targets yielded the same cross-module and intra-UI import pairs for this revision. This checks source selection only. It does not exercise macOS devices.

Use Mermaid for architecture diagrams and Markdown tables for path inventories and import rules. Avoid hand-drawn ASCII and box-drawing diagrams. For a changed path, check the linked symbols, adjust the Mermaid and caption together, and update the revision and index. Preview both themes in a Mermaid-capable Markdown viewer. Verify link targets and make sure connector labels remain visible at page width.

## How to use this documentation

1. Start with [`project/README.md`](project/README.md), [`project/product.md`](project/product.md), and [`project/architecture.md`](project/architecture.md).
2. Before changing UI code, read [`frontend/README.md`](frontend/README.md), [`frontend/design-system.md`](frontend/design-system.md), and [`frontend/ui-patterns.md`](frontend/ui-patterns.md).
3. Before changing core or infrastructure code, read [`backend/README.md`](backend/README.md) and [`backend/orb-backend-plan.md`](backend/orb-backend-plan.md).
4. Before changing build or packaging behavior, read [`operations/local-dev.md`](operations/local-dev.md) and [`operations/deployment.md`](operations/deployment.md).
5. Update the relevant document whenever behavior, boundaries, or commands change.
