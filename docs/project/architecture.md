# Architecture

Orb runs on Apple silicon macOS as **two cooperating Go binaries** built from one workspace (`go.work`, Go 1.27.3): a resident local daemon (`apps/orbd`) and a native MyGo desktop host (`apps/desktop`) ([ADR 007](../decisions/007-voice-first-superagent-harness.md)). Under [ADR 009](../decisions/009-microfrontend-surfaces-and-goals.md), native MyGo retains audio I/O, GPU shaders, menus, and global shortcuts, while rich Goal and Feed surfaces render inside MyGo's built-in `*mygo.WebView` (`WKWebView`) with zero Electron or Chromium runtime overhead (plus a native MyGo fallback for headless tests and snapshots).

## Context diagram

```text
+------------------------------------------------------------------------------+
|                        apps/desktop (Native MyGo Host)                       |
|  - Mic / Speaker (VoiceProcessingIO AEC via infrastructure/audio) [shipped]  |
|  - Menu bar, Alt+Space, 60fps GPU Orb, overlays, screen capture   [shipped]  |
|  - Native FSD UI (ui/shared/runtime.Store -> application.Orb)     [shipped]  |
|  - *mygo.WebView host for Goal & Editorial Feed canvases          [shipped]  |
+---------------------+----------------------------------+---------------------+
                      | Orb Client Protocol (WS + PCM)   | Surface HTTP/WS
                      | (127.0.0.1 + token) [shipped]    | (127.0.0.1 + token via Go bridge)
                      v                                  v
+------------------------------------------------------------------------------+
|                       apps/orbd (Resident Local Daemon)                      |
|  - LaunchAgent single-instance daemon & WS server (internal/server) [shipped]|
|  - Realtime Runtime & DeliveryQueue (packages/core/realtime)        [shipped]|
|      * Native-with-cascade-fallback factory                         [shipped]|
|      * TurnArbitrator (200ms backchannel ducking, staySilentPlan)   [shipped]|
|  - Main Agent & Task Manager (packages/core/{agent,task})           [shipped]|
|      * Task.Reattach + PermissionCeiling / TaskGrantTTL             [shipped]|
|  - BackendPort Gateway (ACP / A2A / Native)                         [shipped]|
|      * WorktreeManager (git worktree write isolation)               [shipped]|
|  - Surface Contract, orb-check, PostComposer & Local Surface MCP    [shipped]|
|  - Orb-only ContextIndex (SQLite FTS5) & read-only Lookout patrol   [shipped]|
+--------------+------------------------+------------------------+-------------+
               |                        |                        |
               v                        v                        v
   Local Coding Agents          LLM / Realtime APIs     ~/Library/Application
   (ACP stdio / A2A / Native)   (HTTPS / WS + Keychain) Support/Orb/
                                                        - orb.db (WAL + FTS5)
                                                        - memory/, skills/
                                                        - surfaces/{goals,feed}/
```

## Module and layer stack

The Go workspace (`go.work`) contains three modules:

1. **`packages/core`** (`orb.local/core`) — depends **only on the Go standard library**.
   - `domain`: entities and value types (`Agent`, `Session`, `Entry`, `Turn`, `Voice`, `FeedItem`, `Trigger`, `Skill`, `Fact`, `Borrowable`, `Goal`, `EvidenceRef`, `FeedPost`, `FeedComment`, `FeedRank`, `SessionWaitingExternal`).
   - `application`: the immutable `State` snapshot, the `Orb` facade (`facade.go`), port interfaces (`ports.go`), `ProjectRuntime`, and legacy Phase 1 handlers slated for retirement once remaining UI settings/skills routes migrate.
   - `agent`, `contextindex`, `gateway`, `llm`, `memory` (with tool-less `Consolidator` and `UndoStore`), `perception`, `proactive` (with read-only `Lookout`), `protocol`, `realtime` (with `TurnArbitrator`), `surface` (LiteXML v1 + `orb-check` + 3-layer prompts), and `task` (`PermissionCeiling` + `TaskGrantTTL`).

2. **`apps/orbd`** (`orb.local/orbd`) — resident daemon (`main.go`, `launchagent.go`).
   - `internal/server`: loopback HTTP/WebSocket control (`/ws`), Surface delegation (`/surface/`), and binary audio framing (`server.go`, `audio.go`).
   - `internal/runtime`: engine wiring (`engine.go`, `voice.go`, `reattach.go`, `surface.go`, `phase1.go`). `openEngine()` imports legacy `tasks.json` / `sessions.json` into `orb.db` (`runtime_tasks`, `gateway_sessions` in migration `003_runtime_convergence.sql`), wires `Reattach`, `factory.Select` (`native-with-cascade-fallback`), `TurnArbitrator`, `surface.Server`, per-agent loopback `surface.MCPServer`, `surface.PostComposer`, `Lookout`, `Consolidator`, and optional voice tools (`look_at_screen`, `memory`, `recall_evidence`); `openLegacy()` remains active for Phase 1 settings/skills/direct-session routes.
   - `infrastructure`: adapters for `gateway/{acp,a2a,native,worktree}`, `realtime/{cascade,dashscope,factory,gemini,openai}`, `surface`, `llm`, `store` (pure-Go SQLite `modernc.org/sqlite` in WAL mode + `contextindex.go` FTS5), `memory` (`USER.md` / `MEMORY.md` libraries with `.docs-*` previous-generation undo), `perception`, `proactive` (`DaemonLookoutSource`, `Watcher`), `hearing` (Silero VAD + speech.cpp Qwen3-ASR worker, `asr`, `speechmodel` installer), `speech` (Kokoro + `say`), `borrow`, `skills`, `keychain`, `models`, and `datapath`.

3. **`apps/desktop`** (`orb.local/desktop`) — native MyGo host (`github.com/egoist/mygo` v0.8.3, Sunbeam `github.com/AstraFoundry/design/packages/mygo`).
   - **Shipped:**
     - `bootstrap`: connects to `orbd` (auto-launching it when absent) via `infrastructure/orbclient`, handles host actions (`screen.snapshot`, `notification.show`), installs the menu bar item, and registers `Alt+Space`. A packaged host compares the running daemon's build stamp with the bundled `orbd` and, when they differ, asks the daemon to exit once it is idle ([ADR 021](../decisions/021-replace-stale-daemon-when-idle.md)).
     - `infrastructure/audio`: macOS `VoiceProcessingIO` capture/playback with OS-level acoustic echo cancellation.
     - `infrastructure/orbclient`: implements `application.Orb` over `packages/core/protocol`.
     - `ui`: native GPU-drawn Feature-Sliced Design layers (`app` → `pages` → `widgets` → `features` → `entities` → `shared`): Goal moons on Home, a sidebar of sections, a `340px` feed rail, and the `/feed` and `/goals` master-detail pages. There is no session page: the user talks to Orb, never to a sub-agent. Legacy pre-daemon packages also remain under `apps/desktop/infrastructure/*` pending cleanup.
     - Feed web shell: the `/feed` and `/goals` pages host one `*mygo.WebView` showing the embedded shell (`ui/pages/feed/shell`, served by `mygo.SetFrontend`). The shell reaches Orb only through the bound `FeedBridge` (`bootstrap/feed.go`). That bridge calls orbd's `/surface` routes from Go (`bootstrap/surfaces.go`: loopback `net/http` with the daemon token as a Bearer header, `coder/websocket` on `/surface/ws`) and pushes `theme:sync`, `feed:focus`, `surface:update` and `context:sync` events. Native MyGo keeps audio, the GPU Orb, moons, the sidebar and overlays. Under `ORB_PREVIEW=1` the bridge uses the preview's in-memory goals and posts.

## Realtime voice policy and turn arbitration

### Settled policy: native Realtime with local Cascade fallback

End-to-end realtime adapters (`apps/orbd/infrastructure/realtime/{dashscope,openai,gemini}`) and the local cascade (`cascade`) are wired through `factory.Select` (`apps/orbd/infrastructure/realtime/factory`) in `apps/orbd/internal/runtime/voice.go`:

- **Preferred native path:** `Settings.Realtime` routes to native end-to-end realtime models (`dashscope` for Qwen Omni / Qwen Audio Realtime, `openai` for OpenAI Realtime, or `gemini` for Gemini Live) when credentials exist and the handshake succeeds.
- **Automatic local fallback:** When cloud credentials are missing, the Mac is offline, or opening the session fails, `openVoice()` falls back to local `cascade`:

```text
Mic (16 kHz mono float32, macOS VoiceProcessingIO AEC)
  -> Optional local voiceprint and wake checks on the desktop (also before native realtime audio)
  -> Silero VAD + Qwen3-ASR 1.7B Q8_0 on the pinned speech.cpp worker (Metal; previews ~1 s, final at end of turn; hotwords from the enabled agents), reusing Arion's verified model and worker when present
  -> End-of-turn detection
  -> Low-latency LLM (streamed) -> Clause chunker
  -> Kokoro TTS (24 kHz mono float32; macOS say fallback)
  -> Speaker (same VoiceProcessingIO unit for AEC reference)
```

The desktop's `micDuplex` applies [voice protection](../decisions/032-local-voice-protection.md) before `orbclient` sends audio. The local `application.VoiceGuard` contract exposes numbered profiles and switches to `runtime.Store`. The desktop holds the embeddings separately from daemon settings, conversation history and snapshots.

### Turn arbitration, barge-in, and delivery receipts

The desktop opens a conversation with a result cutoff. Ordinary tasks completed before opening stay in Feed unless explicitly attached to this conversation. Scheduled wakeups remain eligible. Only a delivered result summary is offered as follow-up context, consumed on the next cascade user turn. Announcements stay out of dialogue consolidation.

Cascade hearing keeps a short rolling pre-roll and waits for 120 ms of Silero activity above a stream-local adaptive level threshold before scheduling recognition. A gap of 80 ms resets an unconfirmed onset. A clear continuation cue in the hypothesis extends the endpoint to 900 ms. Native realtime providers own their own audio detection. See [voice interference and conversational relevance](../research/voice-interference.md).

- **Delivery invariant (`packages/core/realtime`, `packages/core/task`):** `Accepted ≠ Completed ≠ Heard`. Proactive completions and permissions flow through `DeliveryQueue`. A voice session confirms a result only when the host emits `playback.started` / `playback.completed`. A text-only session has no playback: opening it holds the backlog until the typed turn is answered, a completed announcement is heard once, and stopping drops that announcement and holds the rest until the next user turn. This matches qwen-audio-agent, which confirms a non-voice client on response completion (`realtime-presentation-runtime.mjs`).
- **Full-duplex barge-in (`TurnArbitrator`, `packages/core/realtime/arbitrator.go`):** Before flushing playback:
  1. Transient sounds under `200 ms` and recognized bilingual English/Chinese backchannels (such as `"mm"` or `"uh-huh"`) apply audio ducking (`PlaybackDuck` / `PlaybackUnduck`) instead of discarding the response in flight.
  2. Genuine user speech executes `AudioDuplex.Flush()`, marks the interrupted reply (`Turn.Interrupted = true`), leaves running background tasks untouched, and keeps listening active for the new utterance.
  3. `staySilentPlan` gates proactive speech against recent user speech, pending receipts, and quiet hours while `OnBargeIn` emits overlap and interruption metrics.

### Fast-talker / slow-thinker delegation

Orb never blocks a voice turn on a coding agent:

```text
User request -> Realtime Layer (foreground tools: spawn_thinking, update_agent_task,
                get_agent_task_status, cancel_agent_task, respond_permission,
                get_current_time, rest, wake, post_note + OptionalTools)
  |
  +--> Main Agent (packages/core/agent) attributes intent to a Goal [M2]
  |    and dispatches via task.Manager -> BackendPort (ACP / A2A / Native)
  |
  +--> Realtime speaks a one-sentence acknowledgement and returns to listening.
```

## Worktree isolation and crash reattach

- **Crash reattach (`Task.Reattach`, `apps/orbd/internal/runtime/reattach.go`):** Coordinator and project session bindings (`gateway_sessions`) and runtime tasks (`runtime_tasks`) persist atomically in `orb.db`. When `orbd` restarts, `reattachTask` verifies process liveness or ACP `session/load` support and resumes event streaming without replaying already-submitted prompts.
- **Git worktree isolation (`WorktreeManager`, `apps/orbd/infrastructure/gateway/worktree`):** Before dispatching a new write project session in a Git repository, `acp.Adapter` creates an isolated worktree at `<repo>/.orb/worktrees/<slug>-<shortid>` on branch `orb/<slug>-<shortid>` (excluding `.orb/` via `.git/info/exclude`). Read-only inspections (`work.ReadOnly`) share the main checkout, and `ArchiveSession` removes idle worktree checkouts cleanly.

## Goal and Feed micro-frontend surface (ADR 009)

To avoid hardcoding native Go UI components for every rich artifact while keeping zero Electron overhead, Goal and Feed surfaces use a contract-driven micro-frontend architecture across three pillars:

```text
apps/desktop shell (*mygo.WebView, mygo.call("FeedBridge.*"), mygo events)
   ^
   | FeedBridge in Go: 127.0.0.1 HTTP/WS + Bearer token
   v
apps/orbd (infrastructure/surface)
   |-- Surface HTTP/WS (/surface/...) + PostComposer
   |-- Local Surface MCP Server (orb_goal_read, orb_surface_open, orb_surface_patch,
   |                             orb_post_comment, orb_surface_asset, orb_surface_check)
   '-- Synchronous orb-check Validator (packages/core/surface/validator.go)
          |
          v
   surfaces/goals/<id>/goal.xml & surfaces/feed/<id>/post.xml (+ assets/, .state/)
```

1. **MyGo `*mygo.WebView` + `orbd` local Surface HTTP/WS:**
   - The Orb-maintained Shell renders the `Action Dock`, Bloomberg Master-Detail / 2-column Gallery layouts, Post Detail & Comments (`depth=1` hard cap; agent comments never auto-trigger another agent), goal branches, and Sunbeam light/dark tokens. Replies go to Orb only; there is no `@Agent` routing ([ADR 010](../decisions/010-superagent-owned-goals.md)).
   - Custom interactive tools (for example, benchmark tuners or interactive visual inspections) live as single-file HTML assets in `assets/` and mount via `<dynamic src="assets/...">` inside `<iframe sandbox="allow-scripts">` with a path-scoped HMAC in the sandbox URL. The iframe receives no daemon bearer secret. The server rechecks HTML and sets a restrictive CSP on every response.
2. **Contract-first LiteXML + `orb-check` + server-owned `.state/`:**
   - `packages/core/surface` (stdlib-only) defines the declarative LiteXML schema (`<post>`, `<goal>`, `<headline>`, `<why>`, `<takeaways>`, `<diff>`, `<chart>`, `<section>`, `<evidence>`, `<ask>`, `<dynamic>`) and `orb-check`.
   - Every write or `orb_surface_patch` synchronously verifies: (a) tag/attribute allowlists, (b) ChartSpec JSON and Mermaid validity, (c) real provenance of `<evidence>` refs and `assets/*` files against `orb.db` and disk (preventing hallucinated links), and (d) static sandbox safety for `<dynamic>` HTML.
   - Server saves assign stable top-level block `id`s so agents patch only changed blocks without clobbering user edits. Interactive `<ask>` selections, inline highlights, and replies flow through server-exclusive `.state/comments.json` (`snapshot + draft/submit`) back to `Main Agent` and the owning Goal's sessions.
3. **Local Surface MCP & 3-layer on-demand prompt injection (Layers 0–3):**
   - **Layer 0:** The Main Agent plans a format for each useful view and requests confirmation of a saved block. Realtime delegates interactive work. Goal branches carry the admitted Goal ID separately from the model instruction. Only ACP peers advertising HTTP MCP with the Surface server mounted receive tool-specific instructions.
   - **Layer 1 (On-demand spec injection):** `orb_surface_open` injects full LiteXML tags, visual block specs, and a minimal example for a missing document or on request with `writing_spec=true`. Existing documents otherwise return the outline, revisions and unread threads.
   - **Layer 2 (Local Orb Surface MCP):** `orbd` attaches the local Surface MCP server to MCP-capable mounted ACP agents (Cursor, Codex, Claude Code, Qwen Code) with `initialize.instructions` kept within a 2 KiB portable budget so subordinate agents author valid posts and evidenced comments directly.
   - **Layer 3 (`orb-check` validation-as-feedback):** Schema errors, fabricated evidence refs, or sandbox violations return structured line-level errors and repair instructions inside the tool response for single-turn self-repair.

For an existing document, workers can publish in one `orb_surface_asset` call with a new `block_id`, a title and self-contained HTML. For creation or replacement, workers omit `block_id` and stage a self-contained HTML string with `orb_surface_asset` for a specific kind and ID. The server selects a content-addressed path under `assets/`. The worker references the returned path in a dynamic block. Existing documents accept `append` (an array of XML fragments with fresh top-level IDs) together with revision-checked replacements in a single validated save. A duplicate ID rejects the batch. Reopen to verify the saved block. Staging alone does not publish a view.

Voice notes save the full text immediately. A daemon worker queues up to eight pending notes and gives the configured model 30 seconds per note to suggest a single supplementary table, chart, flow or sequence. It cannot add actions or scripts. A full queue, timeout or rejected suggestion leaves the text available. The queue is in memory.

## Plugins: everything Orb can change about itself (ADR 031)

Orb's own parts (voice, agent, memory, surface, lookout, inherit, appearance) and everything added to it are plugins
under one spec ([docs/plugins/spec.md](../plugins/spec.md)): a folder with `orb-plugin.json` and fifteen contribution
points (skills, connectors, prompt fragments, patches to built-in settings, hooks, triggers, agents, context, intents,
cards, pages, widget blocks, page tools, themes, evals).

```text
packages/core/plugin      manifest, check, permissions, prompt slots, patches, scopes, generations, imports
apps/orbd                 plugin host: load, watch, check, stage, hot swap, health, Feed asks, change history
   |  State.Plugins / Views / Tools / Themes / Changes      signed web entries at /surface/plugin/…
   v
apps/desktop              Plugins page, Orb View renderer, Home cards, /x pages, sandboxed web frames (orb-bridge/1)
```

A new generation is checked and staged in a scope of its own; only a clean stage replaces the live one, after the
current voice turn settles, and the old scope's effects are disposed with it. Approvals live in the Feed: a plugin
whose permissions are new or grew waits there. Orb writes plugins for itself through the same path, under the user's
Self-improvement setting and a frozen evaluator ([docs/plugins/self-improvement.md](../plugins/self-improvement.md)).

## Orb-only SQLite FTS5 context index and memory

`packages/core/memory` bounds passive `MEMORY.md` injection (`injectionLimit = 2000`) while `packages/core/contextindex` and `apps/orbd/infrastructure/store/contextindex.go` provide on-demand cold recall:

- **SQLite FTS5 bilingual index (`004_context_fts.sql`):** `orb.db` maintains `context_records` and FTS5 table `context_fts` (`unicode61` tokenizer over `title`, `body`, `files`, plus Go-generated overlapping CJK bigrams in `cjk`), indexing Orb's own `turn`, `entry`, `tool`, `diff`, `goal`, `post`, and `comment` records while demoting routine `noise` rows.
- **Grounded recall tools:** Exposes `recall_evidence` (optional voice tool) and `search_context` / `read_evidence` (Main Agent tools) returning `EvidenceRef` pointers (`goal_id`, `session_id`, `post_id`, `entry_start..entry_end`, `file_paths`) and explicit `{"found":false}` responses when no matching local record exists.
- **Strict `orb-only` boundary:** The index covers *only* sessions, Goals, turns, and Feed records initiated or resumed by Orb itself. Orb never mounts an external Obelisk database and never scans external coding agents' private history directories.
- **Tool-less memory consolidation (`packages/core/memory/consolidate.go`):** Idle `Consolidator` runs pass `Tools: nil`, compact only `MEMORY.md`, leave `USER.md` untouched, and keep the previous generation on disk for atomic `UndoStore` rollback.

## Data directory layout

Default location: `~/Library/Application Support/Orb` (overridden by `ORB_DATA_DIR`).

```text
~/Library/Application Support/Orb/
├── orb.db                # SQLite (WAL): settings, sessions, entries, turns, feed, triggers, skills,
│                         # facts, agent_prefs, runtime_tasks, gateway_sessions, context_records, context_fts
├── tasks.json            # Legacy journal, imported into orb.db on startup
├── sessions.json         # Legacy journal, imported into orb.db on startup
├── memory/               # Selectable memory libraries (USER.md, MEMORY.md, .docs-* previous generation)
├── borrowed.json         # Redacted record of borrowed MCP servers, mounted skill paths, and rules
├── watch-state.json      # Last content fingerprints and excerpts for URL and path triggers
├── skills/               # Command skills (<id>/skill.json) and procedural skills
│                         # (<category>/<name>/SKILL.md), plus autoload.json pins
├── models/               # On-device speech models (dev falls back to workspace/sibling model paths)
├── plugins/              # <id>/ installed and Orb-made plugins, .archive/<id>/<n>/ generations (last 20),
│                         # state.json (enabled, grants, settings, live generation, dev links), changes.json
├── surfaces/
│   ├── goals/<goal-id>/  # goal.xml, assets/, server-owned .state/{tasks,sessions,worktree,comments,answers}.json
│   └── feed/<post-id>/   # post.xml, assets/, server-owned .state/{comments,answers,delivery}.json
└── orbd.log              # Daemon log plus local endpoint discovery/lock files (orbd.json, 0600; includes the running binary's build stamp)
```

Secrets are never written into this directory, the FTS5 index, or prompts. API keys and borrowed secrets are stored in the macOS keychain (service `si.astrafoundry.orb`, plus existing user DeepSeek credentials).

## Milestone rollout summary (M0–M3)

| Milestone | Scope | Primary packages |
| --- | --- | --- |
| **M0** | `orb.db` runtime convergence (`runtime_tasks`/`gateway_sessions`, `ImportLegacyJournals`, `Task.Reattach`), `ProjectRuntime` session projection, and `native-with-cascade-fallback` realtime factory (`openLegacy()` kept only for legacy routes) | `apps/orbd/internal/runtime`, `apps/orbd/infrastructure/store`, `apps/orbd/infrastructure/realtime/factory`, `packages/core/application` |
| **M1** | `WorktreeManager` Git write isolation, `SessionWaitingExternal`, `TurnArbitrator` (200 ms backchannel ducking, `staySilentPlan`, barge-in metrics), `PermissionCeiling` / `TaskGrantTTL` | `apps/orbd/infrastructure/gateway/worktree`, `packages/core/realtime`, `packages/core/task`, `packages/core/domain` |
| **M2** | Goal-first Home/Sidebar, `packages/core/surface` + `orb-check`, `orbd` Surface HTTP/WS & per-agent `orb-surface` MCP, `*mygo.WebView` feed shell + native fallback, `orb-only` SQLite FTS5 `contextindex` | `packages/core/surface`, `packages/core/contextindex`, `apps/orbd/infrastructure/surface`, `apps/desktop/ui`, `apps/desktop/bootstrap` |
| **M3** | Strictly read-only `Lookout` patrol & `PostIdea` loop, tool-less `MEMORY.md` `Consolidator` with `UndoStore`, Phase 2 loopback security boundary documented | `packages/core/proactive`, `apps/orbd/infrastructure/proactive`, `packages/core/memory`, `docs/operations/deployment.md` |

## Phase 2 boundary: cloud steward (planned)

M0–M3 remain strictly local to one Mac. Three architectural seams keep Phase 2 clean without rewriting core logic:

1. **Application facade (`application.Orb`) & `protocol`:** The UI talks only to `application.Orb` (`Snapshot`, `Subscribe`, actions), already transported over local WebSocket between `apps/desktop` and `apps/orbd`.
2. **Agent transport (`gateway.Port` / `BackendPort`):** The domain tracks Orb's own `SessionID` alongside remote agent IDs without leaking PIDs or stdio handles, allowing local child processes and tunneled remote agents to share one session and permission model.
3. **Daemon-hosted micro-frontend (`infrastructure/surface`, M2):** Because Goal and Feed shells are served over `orbd`'s local HTTP/WS endpoint, future mobile or browser companion clients can tunnel to the same surface without rewriting native views.
