# ADR 013: The open page is Orb's tools (AG-UI frontend tools)

## Title

The page the user has open in Orb's window tells the voice agent what it shows and what Orb may do there. The window runs those tools and reports what happened, which is AG-UI's "context + frontend tools" pattern carried over Orb's own daemon–host channel.

## Status

Accepted

- Builds on [ADR 012](012-proactive-offers-feed-approvals-plugins.md): approvals Orb raises itself still go to the Feed.

## Context

In a real session, the user asked "can you see what screen I'm on?" and asked Orb to use its "hands". Orb answered that it could see nothing and had no way to act. Screen capture is off by default, and the voice agent knew nothing about the window the user was looking at.

There were two protocol options:

- **AG-UI.** The client passes its own tools (`RunAgentInput.tools`) and app state (`context`). The agent emits `TOOL_CALL_START/ARGS/END` without running anything. The client runs the tool, with consent where due, and returns a `ToolMessage`.
- **A2UI.** The agent streams declarative UI (`createSurface` / `updateComponents` / `updateDataModel`) for the client to render, and user actions return as events. It solves the agent drawing UI, which Orb's LiteXML surfaces already do. It does not cover operating a page the user has open.

## Decision

1. **Page contract (`packages/core/domain/page.go`):**
   - `domain.Page{Path, Title, Context, Tools, Version}`;
   - `PageTool{Name, Description, Parameters (JSON Schema), Risk}`, where `Risk` is one of `read`, `write`, `destructive`;
   - `PageToolCall` and `PageToolResult`.

   The facade gains `SetPage`, and `State.Page` holds the last page.
2. **The window declares the page each frame** (`runtime.Store.DeclarePage`). The app picks the shown page's `Tools(...)` and adds `go_to` everywhere. When the page changes (path, context or tools), the window bumps `Version` and calls `SetPage` (protocol `setPage`). Context is compact JSON: the list, the item open with its asks, comments and branches, the tab shown, the settings. Secrets never go in it.
3. **Tools run in the window.**
   - The daemon calls host action `page.tool` with a `PageToolCall` (`protocol.ActionPageTool`).
   - The window finds the tool on the main thread and refuses a call made against an older `Version`.
   - A `Run` action (navigation, tabs, filters) runs on the main thread. A `Work` action (answers, replies, settings, removals) runs beside it, as a click's change does.
   - The result goes back as `PageToolResult`, AG-UI's tool message.
4. **The voice agent's side, in the daemon:**
   - The agent gets two fixed tools: `look_at_page`, and `use_page(tool, args)`.
   - Each turn carries a one-line page summary, so the agent knows the page without looking.
   - Fixed tools work with every voice provider. Providers that can update tools mid-session may later expose page tools directly.
5. **Risk is enforced by the daemon, not only the prompt.**
   - `read` runs.
   - `write` runs only while answering a user turn, never from a proactive turn.
   - `destructive` needs a spoken confirmation: the first call asks, and the same call after a new user turn runs.
6. **Tools per page:**
   - **Feed:** `open`, `filter`, `answer_ask`, `reply`, `ask_review`, `pin`, `mute`.
   - **Goals:** `open`, `answer_ask`, `reply`, `ask_review`.
   - **Plugins:** `switch_tab`, `learn_skill`, `remove_skill`, `remove_connector`.
   - **Triggers:** `switch_trigger`, `delete_trigger`.
   - **Settings:** `set_language`, `set_proactivity`, `set_visual`.
   - **Home:** context only.
   - **Everywhere:** `go_to`.

   The Feed and Goals web shell reports its selection and filter (`FeedBridge.ReportView`) and takes filter changes (`feed:filter`), so Orb sees the page as the user does.

## Consequences

- "What am I looking at?" and "answer that one", "open the dark mode goal" or "turn off that trigger" work by voice, without screen capture.
- A page's tools are part of its definition. Adding a control means adding its tool, or deciding it is not one.
- Context is re-serialized on each redrawn frame of the shown page, and sent only when it changes.

## Alternatives considered

- **Screen capture only (`look_at_screen`).** Rejected as the way to use Orb's own window: it sees but cannot act, and it needs a privacy consent.
- **A2UI as the transport.** Rejected for this: it is agent-to-UI rendering. Orb's LiteXML surfaces already play that role, and can map to A2UI later.
- **Registering each page tool as a native function per page change.** Deferred: not every voice provider can change its tools mid-session.
