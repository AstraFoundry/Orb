# ADR 009: Micro-frontend surfaces, Goal-first hierarchy, and declarative contracts

## Title

Adopt Goal as Orb's primary user-facing unit, upgrade the Feed to an editorial post surface with bounded (`depth=1`) agent comments, and render Goal/Feed surfaces through MyGo's native `*mygo.WebView` backed by declarative contracts, `orb-check` validation, and progressive on-demand prompt injection.

## Status

Accepted

- Partially amends [ADR 001](001-native-mygo-app.md) (permitting MyGo's native `*mygo.WebView` exclusively for Goal and Feed canvases instead of banning all webviews).
- Extends [ADR 004](004-operational-feed-and-attention-policy.md) and [ADR 007](007-voice-first-superagent-harness.md).
- Amended by [ADR 010](010-superagent-owned-goals.md): only the superagent opens and dispatches goals, goals hold branch tasks, and human replies route to Orb rather than to an `@Agent`.
- Implementation status: `*mygo.WebView`, `ui.WebView`, and `mygo.NewEvent` are already present in `apps/desktop`'s `github.com/egoist/mygo` (`v0.8.3`) dependency, and `apps/orbd` already serves loopback HTTP/WebSocket control (`apps/orbd/internal/server`). The `Goal` hierarchy, `WorktreeManager`, `packages/core/surface`, `orb-check`, local Surface HTTP/WS + MCP server, and desktop micro-frontend integration are **planned for M1–M2**.

## Context

Phase 1 and the [ADR 007](007-voice-first-superagent-harness.md) daemon refactor established Orb's voice harness, resident daemon (`apps/orbd`), and native MyGo desktop host (`apps/desktop`). However, the current desktop UI (`apps/desktop/ui/pages/home/home.go`) still exposes a Session-first layout: a ring of per-session moons, up to ~200 linear voice turns, and a fixed `340px` right-hand feed list. As daily parallel workflows grow across Cursor, Codex, Claude Code, and background watches, two architectural bottlenecks emerge:

1. **Context fragmentation in Session-first UI.** One user objective routinely spans multiple coding agent sessions and watches. Flat session lists and chronological turn logs force the user to track which sessions belong together, bury outcomes inside intermediate chatter, and collapse urgent blockers, external waits (CI/PR reviews), deliverables, and optional ideas into one narrow column.
2. **Rigid native UI components for rich deliverables.** Hand-coding fixed Go/MyGo UI widgets for every artifact type (interactive diff reviews, benchmark charts, UI screenshot comparisons, comparison tables, inline multi-option decisions) forces complex deliverables back into plain text or bottlenecks UI iteration.

At the same time, `github.com/egoist/mygo` (`v0.8.3`) natively provides `*mygo.WebView` (macOS system `WKWebView`) with `ui.WebView` layout embedding, Go↔JS RPC, `mygo.NewEvent[T]` event dispatch, and native overlay compositing (so native popovers, menus, and toasts render above the web view) without Electron or Chromium memory overhead.

## Decision

### 1. Goal as the sole primary cognitive unit (`goal-first`, planned M1–M2)

- Replace flat per-session lists as the primary user-facing concept with `domain.Goal` (and `EvidenceRef`, `FeedRank`). A `Goal` aggregates cross-turn and cross-agent `Task`s, mounted `Session`s, `Trigger`s/watches, an isolated Git worktree branch (via M1 `WorktreeManager`), user corrections, mute state (`Goal.Muted`), and resulting artifacts.
- Desktop moons and main lists group by `Goal`; underlying per-agent sessions collapse into Goal drill-down views with one-click opening of the Goal's worktree in an IDE or terminal.
- `Main Agent` attributes new requests to an active Goal or opens a new Goal. Brief one-off Q&A turns (for example, checking the time or asking a quick definition) do not create a Goal.
- Distinguish user-blocking permissions (`SessionWaiting` / `GoalNeedsYou`) from external waits (`SessionWaitingExternal` / `GoalWaitingExternal` for CI, PR review, or deployments) so external waits remain quiet in the Feed instead of triggering unprompted speech.

### 2. Editorial Feed with bounded agent comments (`depth=1`, planned M2)

- Upgrade the `340px` sidebar list into a dedicated wide-screen **Feed** view (defaulting to a Bloomberg-style Master-Detail Intelligence Stream with an optional 2-column Gallery Cards layout), while the Home voice stage retains a compact `Action Dock` and top 3 high-priority preview cards.
- Physically separate urgent blockers (permission requests, failures) into a top `Action Dock` (hidden when empty). Below it, merge related events (`TopicKey` / `GoalID`) into evolving **Posts** (`headline`, `why`, three takeaways, `EvidenceRef` capsules, inline `<ask>` cards, and strictly real artifact anchors such as diff bars, test/latency charts, real screenshots, or comparison tables — never decorative AI-generated images).
- Under each Post, allow only four high-signal comment kinds:
  1. **Execution Notes** — participating agents on the Goal attach diff or test evidence.
  2. **Read-Only Cross-Review** — another mounted agent inspects deliverables with strictly read-only permissions, reporting only verifiable incremental issues (or staying silent / posting a compact clean check).
  3. **External Signal Follow-up** — CI or watch updates append to the existing post and bump it rather than creating duplicate posts.
  4. **Human Reply = Steer** — a user comment or `@Agent` mention dispatches directly to the owning Goal and appends the result in-thread.
- **Hard comment depth bound (`depth=1`):** Agent A commenting never automatically triggers Agent B to reply to Agent A. Participating agents leave execution notes automatically; cross-reviews default to explicit user trigger (`@Agent` or UI button, with an optional toggle for one bounded read-only review on key code delivery or PR-ready milestones). Regardless of visual agent badges in comments, spoken output remains strictly Orb's single voice.

### 3. Native MyGo shell + `*mygo.WebView` micro-frontend (amending ADR 001, planned M2)

- Native Go/MyGo retains Orb's acoustic, GPU-stage, and macOS integration moat: menu bar tray, `Alt+Space` global shortcut, CoreAudio `VoiceProcessingIO` AEC (`apps/desktop/infrastructure/audio`), 60fps GPU Orb shader and Goal moons, sidebar, and native overlays/toasts.
- Rich Goal canvases and the Editorial Feed Shell mount inside MyGo's native `*mygo.WebView` (`WKWebView`), loading from `orbd`'s local Surface HTTP/WebSocket server (`127.0.0.1` + token auth) with Sunbeam light/dark tokens synchronized from the host.
- Custom interactive artifacts (such as benchmark tuners or visual inspection widgets) are authored as single-file HTML assets in `assets/` and mounted via `<dynamic src="assets/...">` inside `<iframe sandbox="allow-scripts">` receiving `window.orbProps`, with cookies, storage, external scripts, and arbitrary network access disabled and interactive widget state preserved across hot updates.

### 4. Contract-first storage, `orb-check` validator, and server-owned state (planned M2)

- Keep declarative XML contracts as the single source of truth on disk alongside server-owned runtime state:
  - `<data>/goals/<goal-id>/goal.xml`, `assets/`, and server-exclusive `.state/` (`sessions.json`, `worktree.json`, `comments.json`)
  - `<data>/feed/<post-id>/post.xml`, `assets/`, and server-exclusive `.state/` (`comments.json`, `delivery.json`)
  - Agents cannot write `.state/`.
- Add `packages/core/surface` (importing only the Go standard library) to define the LiteXML contract (`<post>`, `<goal>`, `<headline>`, `<why>`, `<takeaways>`, `<diff>`, `<chart>`, `<section>`, `<evidence>`, `<ask>`, `<dynamic>`) and the synchronous `orb-check` validator (`packages/core/surface/validator.go`), which enforces:
  1. Tag and attribute allowlists.
  2. ChartSpec JSON and Mermaid syntax validity.
  3. Real provenance verification: every `<evidence>` reference and `assets/*` path must exist in `orb.db` or on disk (blocking hallucinated citations).
  4. Static sandbox scanning of `<dynamic>` assets to reject external script references and disallowed browser APIs.
- Server saves assign stable top-level block `id`s so agents perform minimal block patches (`orb_surface_patch`) without overwriting concurrent user edits or inline annotations (`comments.json + snapshot + draft/submit` round-trip).

### 5. Local Surface MCP and progressive on-demand prompt injection (planned M2)

- Keep voice context lean by splitting surface guidance into progressive tiers (Layers 0–3):
  - **Layer 0 — Always-on minimal routing (`< 150` tokens):** instructs `Realtime` and `Main Agent` when to create a Goal, publish a Post, or append a Comment, with no XML syntax included.
  - **Layer 1 — On-demand spec injection:** calling `orb_surface_open` on a missing document returns the full LiteXML vocabulary, visual block rules, and minimal example; opening an existing document returns only the outline, stable block IDs, and unread comment threads.
  - **Layer 2 — Local Orb Surface MCP server:** `orbd` exposes `orb_goal_read`, `orb_surface_open`, `orb_surface_patch`, `orb_post_comment`, and `orb_evidence_search` to mounted MCP-capable ACP agents (such as Cursor, Codex, Claude Code, and Qwen Code), keeping `initialize.instructions` within a 2 KiB portable budget so mounted agents author contract-compliant Posts and evidenced Comments directly.
  - **Layer 3 — Validation-as-feedback (`Error-as-Prompt`):** when `orb-check` rejects invalid markup, fabricated evidence, or unsafe `<dynamic>` scripts, structured line-level errors and repair instructions are returned in the tool result for one-turn self-healing.

## Consequences

- **Zero Electron/Chromium overhead.** Using MyGo's native `*mygo.WebView` (`WKWebView`) preserves a single desktop binary while unlocking rich HTML/CSS/SVG/Chart/Diff rendering and sandboxed interactive micro-blocks.
- **Core remains stdlib-only.** Contract parsing and `orb-check` validation live in `packages/core/surface` using only the Go standard library; the HTTP/WS Surface server, MCP server, and SQLite persistence stay in `apps/orbd/infrastructure`.
- **Grounded, low-noise multi-agent surfaces.** `orb-check` blocks ungrounded `<evidence>` citations before rendering, `depth=1` prevents runaway agent comment loops, and `Action Dock` keeps urgent approvals separated from informational posts.
- **Remote-ready surface transport.** Serving Goal and Feed surfaces from `orbd`'s loopback HTTP/WS server aligns directly with the Phase 2 remote/mobile client boundary.
- **Additional surface maintenance.** Orb must maintain a small static Shell bundle, CSP/sandbox rules, and the Go↔JS RPC bridge alongside native MyGo views, and depends on M0 (`orb.db` unification) and M1 (`WorktreeManager`) before M2 rollout.

## Alternatives considered

- **Pure Go/MyGo native widgets for all Goal and Feed artifacts:** Rejected. Every new rich artifact format would require custom MyGo layout and rendering primitives or collapse into plain text.
- **Opening Feed/Goal canvases in an external web browser tab:** Rejected as the primary desktop workflow. Splits user focus away from the native Orb stage, menu bar, and `Alt+Space` global shortcut, even though `orbd`'s HTTP/WS surface keeps browser access viable for Phase 2 remote use.
- **Full Electron/Chromium rewrite:** Rejected for the same memory, audio AEC, and native macOS lifecycle reasons recorded in [ADR 001](001-native-mygo-app.md).
- **Unbounded agent-to-agent comment threads or flat per-turn feed cards:** Rejected. Unbounded threads waste tokens and create persona chatter; flat per-turn cards fragment parallel work across the sidebar.
- **Injecting full surface schemas into permanent voice prompts:** Rejected. Inflates voice context size and degrades time-to-first-token latency.

## References

- [`001-native-mygo-app.md`](001-native-mygo-app.md)
- [`004-operational-feed-and-attention-policy.md`](004-operational-feed-and-attention-policy.md)
- [`007-voice-first-superagent-harness.md`](007-voice-first-superagent-harness.md)
- [`../project/product.md`](../project/product.md)
- [`../project/architecture.md`](../project/architecture.md)
