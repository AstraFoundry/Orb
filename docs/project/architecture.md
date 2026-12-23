# Architecture

Orb runs on Apple silicon macOS as **two cooperating Go binaries** built from one workspace (`go.work`, Go 1.27.3): a resident local daemon (`apps/orbd`) and a native MyGo desktop host (`apps/desktop`) ([ADR 007](../decisions/007-voice-first-superagent-harness.md)). Under [ADR 009](../decisions/009-microfrontend-surfaces-and-goals.md), native MyGo retains audio I/O, GPU shaders, menus, and global shortcuts, while rich Goal and Feed surfaces render inside MyGo's built-in `*mygo.WebView` (`WKWebView`) with zero Electron or Chromium runtime overhead (plus a native MyGo fallback for headless tests and snapshots).

## Context diagram

**Which calls cross the process boundary?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    subgraph Desktop["apps/desktop · macOS host"]
        UI["Native UI and audio"] <-->|Actions, state and PCM| C["orbclient"]
        Web["Goals and Feed WebViews"] <-->|Page calls and events| B["Go bridges"]
    end
    subgraph Daemon["apps/orbd · local daemon"]
        WS["Control server"] <-->|Commands and events| E["Runtime engine"]
        S["Surface server"] <-->|Queries and changes| G["Goal boards and reader"]
        end
    C <-->|WebSocket /ws| WS
    B <-->|HTTP and WS /surface/| S
```

A control socket carries state and audio. Go bridges use the surface endpoints for documents and change events. The [system overview](../../README.md#architecture) shows agents, storage and model providers beyond this boundary.

[`connectDaemon`](../../apps/desktop/bootstrap/core.go#L25) · [`ServeHTTP`](../../apps/orbd/internal/server/server.go#L67) · [`openEngine`](../../apps/orbd/internal/runtime/engine.go#L130)

## Module and layer stack

[The workspace](../../go.work) contains three product modules and a test module. Arrows here denote Go dependencies, unlike the runtime messages above. The desktop and daemon communicate through the shared protocol. See [backend dependencies](../backend/README.md#dependency-rule) for package boundaries.

**Which modules depend on one another at build time?** · [Imports · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart LR
    Q["qta"] -->|UI trials| D["apps/desktop"]
    Q -->|Agent adapters| R["apps/orbd"]
    Q -->|Test contracts| C["packages/core"]
    D -->|Compatibility| R
    R -->|Audio and legacy ACP| D
    D -->|UI contract| C
    R -->|Runtime contracts| C
```

Desktop compatibility packages and daemon adapters create a cycle at module granularity. Go packages remain acyclic. For example, [desktop store aliases](../../apps/desktop/infrastructure/store/compat.go) reference daemon code while [daemon speech](../../apps/orbd/infrastructure/speech/speech.go) uses desktop audio helpers.

[`go.work`](../../go.work) · [`borrow/compat.go`](../../apps/desktop/infrastructure/borrow/compat.go) · [`runtime/phase1.go`](../../apps/orbd/internal/runtime/phase1.go) · [`orbtrial/live.go`](../../qta/cmd/orbtrial/live.go)

1. **`packages/core`** (`orb.local/core`) — depends **only on the Go standard library**.
   - `domain`: entities and value types (`Agent`, `Session`, `Entry`, `Turn`, `Voice`, `FeedItem`, `Trigger`, `Skill`, `Fact`, `Borrowable`, `Goal`, `EvidenceRef`, `FeedPost`, `FeedComment`, `FeedRank`, `SessionWaitingExternal`).
   - `application`: the immutable `State` snapshot, the `Orb` facade (`facade.go`), port interfaces (`ports.go`), `ProjectRuntime`, and legacy Phase 1 handlers slated for retirement once remaining UI settings/skills routes migrate.
   - `agent`, `contextindex`, `gateway`, `llm`, `memory` (with tool-less `Consolidator` and `UndoStore`), `perception`, `proactive` (with read-only `Lookout`), `protocol`, `realtime` (with `TurnArbitrator`), `surface` (LiteXML v1 + `orb-check` + 3-layer prompts), and `task` (`PermissionCeiling` + `TaskGrantTTL`).

2. **`apps/orbd`** (`orb.local/orbd`) — resident daemon (`main.go`, `launchagent.go`).
   - `internal/server`: loopback HTTP/WebSocket control (`/ws`), Surface delegation (`/surface/`), and binary audio framing (`server.go`, `audio.go`).
   - `internal/runtime`: engine wiring (`engine.go`, `voice.go`, `reattach.go`, `surface.go`, `phase1.go`). `openEngine()` imports legacy `tasks.json` / `sessions.json` into `orb.db` (`runtime_tasks`, `gateway_sessions` in migration `003_runtime_convergence.sql`), wires `Reattach`, `factory.SelectWithOptions` (`native-with-cascade-fallback`), `TurnArbitrator`, `surface.Server`, per-agent loopback `surface.MCPServer`, the editorial reader, `Lookout`, `Consolidator`, and optional voice tools (`look_at_screen`, `memory`, `recall_evidence`); `openLegacy()` remains active for Phase 1 settings/skills/direct-session routes.
   - `infrastructure`: adapters for `gateway/{acp,a2a,native,worktree}`, `realtime/{cascade,dashscope,factory,gemini,openai}`, `surface`, `llm`, `store` (pure-Go SQLite `modernc.org/sqlite` in WAL mode + `contextindex.go` FTS5), `memory` (`USER.md` / `MEMORY.md` libraries with `.docs-*` previous-generation undo), `perception`, `proactive` (`DaemonLookoutSource`, `Watcher`), `hearing` (Silero VAD + speech.cpp Qwen3-ASR worker, `asr`, `speechmodel` installer), `speech` (local and cloud synthesis), `borrow`, `skills`, `keychain`, `models`, and `datapath`.

3. **`apps/desktop`** (`orb.local/desktop`) — native MyGo host (`github.com/egoist/mygo` v0.8.3, Sunbeam `github.com/AstraFoundry/design/packages/mygo`).
   - **Shipped:**
     - `bootstrap`: connects to `orbd` (auto-launching it when absent) via `infrastructure/orbclient`, handles host actions (`screen.snapshot`, `notification.show`), installs the menu bar item, and registers `Alt+Space`. A packaged host compares the running daemon's build stamp with the bundled `orbd` and, when they differ, asks the daemon to exit once it is idle ([ADR 021](../decisions/021-replace-stale-daemon-when-idle.md)).
     - `infrastructure/audio`: macOS `VoiceProcessingIO` capture/playback with OS-level acoustic echo cancellation.
     - `infrastructure/orbclient`: implements `application.Orb` over `packages/core/protocol`.
     - `ui`: native GPU-drawn Feature-Sliced Design layers (`app` → `pages` → `widgets` → `features` → `entities` → `shared`): Goal moons on Home, a sidebar of sections, Home actions and separate `/feed` and `/goals` pages. There is no session page: the user talks to Orb, never to a sub-agent. Legacy pre-daemon packages also remain under `apps/desktop/infrastructure/*` pending cleanup.
     - Two embedded documents in `ui/shared/shell` serve independent pages. `/goals` opens the work directory and latest board via GoalsBridge. Earlier delivery links open the compatibility view there. `/feed` opens reader.html via FeedBridge. The host keeps navigation, native fallback, theme, audio, moons and local transport. Scoped WebSocket subscriptions follow goals, actions and reading independently. The host adds the bearer credential in Go. See [ADR 033](../decisions/033-goal-boards-and-editorial-reader.md).

4. **`qta`** (`orb.local/qta`) — [acceptance cases and the trial runner](../../qta/). These are separate from the two shipped processes.

## Realtime voice policy and turn arbitration

### Settled policy: native Realtime with local Cascade fallback

End-to-end realtime adapters (`apps/orbd/infrastructure/realtime/{dashscope,openai,gemini}`) and the local cascade (`cascade`) are wired through `factory.SelectWithOptions` (`apps/orbd/infrastructure/realtime/factory`) in `apps/orbd/internal/runtime/voice.go`:

- **Preferred native path:** `Settings.Realtime` routes to native end-to-end realtime models (`dashscope` for Qwen Omni / Qwen Audio Realtime, `openai` for OpenAI Realtime, or `gemini` for Gemini Live) when credentials exist and the handshake succeeds.
- **Cascade path.** The [factory](../../apps/orbd/infrastructure/realtime/factory/factory.go) selects cascade directly or as a fallback when native voice cannot open. Recognition, reasoning and synthesis can each use a configured provider. Local orchestration alone does not guarantee offline operation.

**How does microphone audio become a spoken reply?** · [Data flow · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    M["Microphone · echo cancellation"] -->|capture| V["Desktop voice protection"]
    V -->|Admitted audio| R{"Native voice?"}
    R -->|Yes| N["Native speech model"]
    R -->|No or cascade selected| A["Silero VAD and selected ASR"]
    A -->|transcript| L["Streaming language model"]
    L -->|streamed text| K["Clause chunker and TTS"]
    K -->|PCM| O["Daemon playback stream"]
    N -->|response audio| O
    O -->|audio frames| P["Desktop speaker"]
```

Admitted audio enters the selected voice path. Native and cascaded speech converge on desktop playback. Text-only sessions skip device I/O.

[`openVoice`](../../apps/orbd/internal/runtime/voice.go#L288) · [`cascade/response.go`](../../apps/orbd/infrastructure/realtime/cascade/response.go) · [`server/audio.go`](../../apps/orbd/internal/server/audio.go)

The desktop's `micDuplex` applies [voice protection](../decisions/032-local-voice-protection.md) before `orbclient` sends audio. The local `application.VoiceGuard` contract exposes numbered profiles and switches to `runtime.Store`. The desktop holds the embeddings separately from daemon settings, conversation history and snapshots.

### Turn arbitration, barge-in, and delivery receipts

For an audio result, the [delivery queue](../../packages/core/realtime/delivery.go) tracks generation separately from the [device receipts](../../apps/orbd/internal/server/audio.go). The host can start playing while generation continues.

**When is a spoken result considered heard?** · [Sequence · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
sequenceDiagram
    autonumber
    participant Q as Realtime queue
    participant T as Tasks
    participant V as Voice provider
    participant H as Desktop audio
    Q->>T: Claim eligible result
    T-->>Q: Notification lease
    Q->>V: Request speech
    V--)Q: Stream response audio
    Q-)H: Forward audio by ID
    opt Host starts playback
        H-->>Q: Started
        Q->>T: Mark notified
    end
    alt Response ends and matching playback drains
        Q->>T: Acknowledge heard
    else User interrupts
        Q->>H: Flush playback
        Q->>T: Release lease without marking heard
    end
```

Playback start marks a notification. Hearing requires completion of the response and matching device playback.

[`receipt`](../../packages/core/realtime/delivery.go#L128) · [`AcknowledgeNotification`](../../packages/core/task/delivery.go#L142) · [`receipt`](../../apps/orbd/internal/server/audio.go#L166)

#### Interruption policy

**When does speech stop a reply?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    S["Speech onset"] -->|Check active reply| G{"Guard active?"}
    G -->|Ordinary guarded reply| D["Duck playback"]
    D -->|Assess overlap| B{"Backchannel or noise?"}
    B -->|Brief overlap| U["Restore volume"]
    B -->|Caller takes turn| F["Flush playback"]
    G -->|Return update or guard off| F
    F -->|Admit input| I["Listen for the new turn"]
```

Guarded playback can recover from a brief overlap. A return update yields immediately, and ongoing tasks continue independently.

[`guardedPlayback`](../../packages/core/realtime/runtime.go#L565) · [`realtime/arbitrator.go`](../../packages/core/realtime/arbitrator.go)

The daemon sets a result cutoff when opening a conversation. Ordinary tasks completed before opening stay with their Goal or in Home history unless explicitly attached to this conversation. Scheduled wakeups remain eligible. An [explicit return](product.md#returning-to-a-goal) may admit one prepared receipt across the cutoff. Only a delivered result summary is offered as follow-up context, consumed on the next cascade user turn. Announcements stay out of dialogue consolidation.

[Desktop continuity](../decisions/052-live-continuity.md) separates an expiring task reference and confirmed artwork from per-turn execution. Onset may warm the authorized local window sampler. A nonblank draft revokes prior work before submission. The host rechecks the active surface and retains the latest sample only. Cascade uses a paired picture when eligible. Native image-capable calls use a cursor and an expiring send context.

[Object edits](../decisions/053-object-edits.md) use an immutable member catalog within each confirmed drawing layer. Cascade resolves a [single or collection edit](../decisions/060-collection-edits.md) against the latest confirmed version. Disjoint patches read the same prior positions and emit one layer replacement. [Scene activity](../decisions/061-scene-activity.md) permits independently identified objects to share a position within or across layers. Back-to-front order survives an edit to a hidden member. A request can name a protected landmark without restricting the available destinations. The host stages compound changes until the complete frame is ready. No additional capture, input permission or desktop intent classification is required.

[Spatial observation](../decisions/062-spatial-observation.md) keeps authored coordinates and measured cell membership separate. Planning, review and answers use the same measured ordering. A preflight veto can supply measured feedback to one authorized revision. The runtime verifies submission and scope without interpreting the activity. The native overlay can add presentation-only contrast to free paths without changing the editable scene.

[Object motion and correction](../decisions/057-confirmed-motion.md) feed a short history of confirmed scene changes back into selection. The model chooses whether to explain, revise or reverse a prior change. The host can withdraw a mistaken addition and play a translation on the original layer in one revision. Only the final matched receipt publishes the new member catalog. A separate speech step describes its actual changes and cannot invoke display operations.

[Layer paint](../decisions/056-layer-paint.md) follows the same ownership boundary. The model selects a layer and the scope of color choice in the original turn decision. A member selection can split identical paint across different objects. Structural replacements can change grid dimensions. The palette planner sees existing paint, the allowed destinations, protected sources and the attached background separately. It may revise a rejected mapping once before submission. Only the replacement goes to the display host. A matching receipt publishes the new paint and updates attached coordinate frames. A failed local proposal records no dispatch. The reply and its reviewer share the observed transitions or the specific rejection evidence. Neither can issue or replay a command.

```mermaid
flowchart LR
    A[Confirmed layer and edit scope] --> B[Plan substitutions]
    B --> C{Valid replacement?}
    C -->|Recoverable once| B
    C -->|Declined or exhausted| D[Explain without drawing]
    C -->|Yes| E[Stage one layer]
    E --> F{Matching receipt?}
    F -->|Yes| G[Publish palette and attachments]
    F -->|No| H[Withhold confirmation]
    G --> I[Describe confirmed changes]
    I --> J[Review without tools]
    D --> J
```

Cascade hearing keeps a short rolling pre-roll and waits for 120 ms of Silero activity above a stream-local adaptive level threshold before scheduling recognition. A gap of 80 ms resets an unconfirmed onset. The default 500 ms endpoint extends to 900 ms for resumed speech, short fragments and continuation punctuation. Native realtime providers own their own audio detection. See [voice interference and conversational relevance](../research/voice-interference.md).

- **Delivery invariant (`packages/core/realtime`, `packages/core/task`):** `Accepted ≠ Completed ≠ Heard`. Proactive completions and permissions flow through `DeliveryQueue`. A voice session confirms a result only when the host emits `playback.started` / `playback.completed`. A text-only session has no playback: opening it holds the backlog until the typed turn is answered, a completed announcement is heard once, and stopping drops that announcement and holds the rest until the next user turn. This matches qwen-audio-agent, which confirms a non-voice client on response completion (`realtime-presentation-runtime.mjs`).
- **Ordinary guarded playback.** The [turn arbitrator](../../packages/core/realtime/arbitrator.go) distinguishes brief overlap from a new turn.
  1. A brief overlap ducks playback. Cascade can classify a final transcript as a listener signal asynchronously, with a one-second deadline. Only a definite listener signal or transient noise can restore playback. A pending answer or review takes precedence. See [turn authority](../decisions/050-turn-authority.md).
  2. Genuine user speech executes `AudioDuplex.Flush()`, marks the interrupted reply (`Turn.Interrupted = true`), leaves running background tasks untouched, and keeps listening active for the new utterance.
  3. `staySilentPlan` gates proactive speech against recent user speech, pending receipts, and quiet hours while `OnBargeIn` emits overlap and interruption metrics.

### Fast-talker / slow-thinker delegation

Voice stays available during delegated work. The two branches below can overlap.

**How can the caller check progress while a worker runs?** · [Sequence · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
sequenceDiagram
    autonumber
    actor U as User
    participant V as Realtime
    participant T as Tasks
    participant M as Main Agent
    participant A as ACP
    U->>V: Request
    V->>T: spawn_thinking
    T->>T: Schedule task
    par Foreground
        T-->>V: Task ID
        V-->>U: Acknowledge
        opt User asks for progress
            U->>V: Progress?
            V->>T: Query by ID
            T-->>V: Current state
        end
    and Background
        T-)M: Start worker
        M->>M: Plan work
        M->>A: Dispatch via gateway
        A-->>M: Outcome and evidence
        M-->>T: Final result
        T--)V: Result event
    end
```

The task manager returns a receipt while its worker runs asynchronously. In this example the Main Agent delegates a branch over ACP.

[`realtime/tools.go`](../../packages/core/realtime/tools.go) · [`Submit`](../../packages/core/task/manager.go#L220) · [`openEngine`](../../apps/orbd/internal/runtime/engine.go#L130)

The [manager](../../packages/core/task/manager.go) can join matching in-flight work. A joined caller receives the existing receipt. See [goal ownership](../backend/domain.md#goal-ownership) for how requests relate to branches.

## Worktree isolation and crash reattach

### Branch allocation

**Where does a fresh branch run?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    B["New branch attempt"] -->|admit work| S["Reserve distinct ACP session"]
    S -->|check mode| A{"Write access?"}
    A -->|No| R["Read original folder"]
    A -->|Yes| G{"Git HEAD exists?"}
    G -->|Yes| W["Allocate isolated worktree"]
    G -->|No| D["Use project directory"]
    W -->|worktree| P["Dispatch in bound directory"]
    R -->|folder| P
    D -->|path| P
```

The session identifies an attempt. Only writes in a repository with a commit receive a separate Git checkout on this path.

[`allocateProject`](../../apps/orbd/infrastructure/gateway/acp/adapter.go#L399) · [`Ensure`](../../apps/orbd/infrastructure/gateway/worktree/manager.go#L32)

**Git worktree isolation.** Before dispatching a new write project session in a Git repository with a commit, `acp.Adapter` creates an isolated worktree at `<repo>/.orb/worktrees/<slug>-<shortid>` on branch `orb/<slug>-<shortid>` (excluding `.orb/` via `.git/info/exclude`). Read-only inspections (`work.ReadOnly`) share the main checkout, and `ArchiveSession` removes idle worktree checkouts cleanly.

### Recovery after restart

[Restart recovery](../../apps/orbd/internal/runtime/reattach.go) requires a backend that can verify and observe the original turn. Loading session history alone cannot prove that this turn is still running. The [task manager](../../packages/core/task/manager.go) does not resend the prompt. The observer path below is exercised by a [test backend](../../apps/orbd/internal/runtime/reattach_test.go). The mounted ACP adapter currently lacks this observer contract.

**What can the daemon recover after restart?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    R["Reload runtime_tasks"] -->|read receipt| S{"Persisted state"}
    S -->|Terminal| K["Keep existing result"]
    S -->|Cancelling| C["Mark cancelled"]
    S -->|Delegated or finalizing| B{"Bindings found?"}
    B -->|Yes| V{"All turns verified?"}
    V -->|Yes| W["WaitTask on original turns"]
    W -->|agent outcomes| O["Record recovered outcome"]
    S -->|Other unfinished| F["Record recovery failure"]
    B -->|No| F
    V -->|No| F
```

Recovery requires every observer to verify its original turn. Unrecoverable work fails without replaying a prompt.

[`task/manager.go`](../../packages/core/task/manager.go) · [`reattachTask`](../../apps/orbd/internal/runtime/reattach.go#L30)

## Goal and Feed micro-frontend surface (ADR 009)

[ADR 033](../decisions/033-goal-boards-and-editorial-reader.md) separates work from reading. A completed task can update a board even when the reader has no sources. Earlier delivery links remain available in the work shell.

**Does a completed task publish a story?** · [Data flow · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    T["Task checkpoint"] -->|save result| J["Receipt journal"]
    J -->|Goal binding| G["Goal board"]
    J -->|Unbound result| H["Home actions"]
    G -->|board snapshot| B["GoalsBridge"]
    B -->|render| W["index.html · work"]
    S["Consented reading sources"] -->|fetch text| R["Editorial research"]
    R -->|Verified publication| P["Stories and preferences"]
    P -->|story page| F["FeedBridge"]
    F -->|render| D["reader.html · reading"]
    D -.->|Explicit delegation| A["Task manager"]
```

Task receipts feed goals and Home. Reading uses independent sources and only an explicit delegation creates new work from discussion.

[`recordResult`](../../apps/orbd/infrastructure/store/boards.go#L23) · [`Scan`](../../apps/orbd/infrastructure/surface/research.go#L46) · [`surfaceReplyHandler`](../../apps/orbd/internal/runtime/surface.go#L260)

See [board storage](../backend/database.md#board-journal), [reader publication](product.md#editorial-feed) and [desktop bridges](../frontend/ui-patterns.md#embedded-documents-uisharedshell).

1. **MyGo WebViews and local transport.** The Go bridges hold credentials and fetch authoritative data after scoped change events.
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

### Surface authoring and validation

**How does an agent publish a valid block?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    A["ACP worker with Surface MCP"] -->|Open| O["Outline or writing spec"]
    O -->|author blocks| P["Propose document or patch"]
    P -->|check request| V["Validate schema, evidence and assets"]
    V -->|Errors and hints| A
    V -->|Valid| S["Save blocks and revision"]
    S -->|surface event| N["Notify subscribed host"]
    N -->|refetch| R["Read current document"]
```

The agent can repair a rejected patch using validation feedback. A successful save lets subscribers refresh the document.

[`call`](../../apps/orbd/infrastructure/surface/mcp.go#L143) · [`surface/validator.go`](../../packages/core/surface/validator.go) · [`surface/store.go`](../../apps/orbd/infrastructure/surface/store.go)

The [surface contract](../../packages/core/surface/) validates authored content. Server-owned interaction state and typed permissions have separate write paths.

For an existing document, workers can publish in one `orb_surface_asset` call with a new `block_id`, a title and self-contained HTML. For creation or replacement, workers omit `block_id` and stage a self-contained HTML string with `orb_surface_asset` for a specific kind and ID. The server selects a content-addressed path under `assets/`. The worker references the returned path in a dynamic block. Existing documents accept `append` (an array of XML fragments with fresh top-level IDs) together with revision-checked replacements in a single validated save. A duplicate ID rejects the batch. Reopen to verify the saved block. Staging alone does not publish a view.

Voice notes save the full text immediately. A daemon worker queues up to eight pending notes and gives the configured model 30 seconds per note to suggest a single supplementary table, chart, flow or sequence. It cannot add actions or scripts. A full queue, timeout or rejected suggestion leaves the text available. The queue is in memory.

## Plugins: everything Orb can change about itself (ADR 031)

Orb's own parts (voice, agent, memory, surface, lookout, inherit, appearance) and everything added to it are plugins
under one spec ([lifecycle](../plugins/spec.md#8-lifecycle-and-hot-swap)): a folder with `orb-plugin.json` and fifteen contribution
points (skills, connectors, prompt fragments, patches to built-in settings, hooks, triggers, agents, context, intents,
cards, pages, widget blocks, page tools, themes, evals).

**How does an enabled plugin reach the desktop?** · [Runtime · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TB
    F["Plugin directory"] -->|manifest| C["Core manifest and scope checks"]
    C -->|validated contributions| H["Daemon plugin host"]
    H -->|Stage and activate| G["Live generation"]
    G -->|State projection| D["Desktop plugin views and tools"]
    G -->|Signed web entry| W["Sandboxed frame"]
    W <-->|orb-bridge/1| B["Desktop bridge"]
    B -->|Scoped action| H
```

Native contributions arrive in projected state. Web entries use a signed URL and a scoped action bridge.

[`Project`](../../apps/orbd/infrastructure/plugins/project.go#L25) · [`ServeHTTP`](../../apps/orbd/infrastructure/plugins/web.go#L54) · [`bootstrap/plugins.go`](../../apps/desktop/bootstrap/plugins.go)

A new generation is checked and staged in a scope of its own; only a clean stage replaces the live one, after the
current voice turn settles, and the old scope's effects are disposed with it. Approvals live in the Feed: a plugin
whose permissions are new or grew waits there. Orb writes plugins for itself through the same path, under the user's
Self-improvement setting and a frozen evaluator ([docs/plugins/self-improvement.md](../plugins/self-improvement.md)).

## Task continuity across Cascade turns

[ADR 058](../decisions/058-task-evidence.md) pairs a bounded, in-memory record of attempted operations with the confirmed scene. DesktopContinuation transfers both across typed and spoken sessions. Each of the eight most recent attempts expires three minutes after publication. The latest operation in a turn can replace an intermediate status. Accepted delegation, delivered input and observed results are distinct. Only the matching host receipt can commit a drawing. The most recent tool-free reply can explain a deliberate non-action without granting permission.

[ADR 059](../decisions/059-movement-history.md) separates continued access to confirmed artwork within the daemon from historical recall. The drawing handoff lasts up to 30 minutes. A library-scoped SQLite record can supply the last eligible movement or rejection for 24 hours across restarts. This restores no authority, surface or pending action.

The selector can bind a prescribed edit directly to a unique collection. The member schema comes from that version, including IDs, coordinates and supported operations. The agent observes the ordered surrounding layers, selected catalog and measured changes before planning. It reasons about the rules of an ongoing activity and can revise a vetoed choice once before dispatch. A delegated action can link movements and a reviewed removal at an arrival position. A stacked origin requires explicit identity. For a prescribed move the reviewer receives the measured displacement and the destination relative to other members in a single coordinate system. Display input still requires independent authority.

The selector and member planner use the available references to choose the next step. The runtime validates the proposal, authority and receipts without classifying the transcript. On final drawing packets the desktop attests to the committed stroke. Cascade compares it with the projected geometry before publishing the new version. An uncertain submission is never an automatic retry. This check is independent of native pixel replay. A pre-dispatch check evaluates the actual proposed changes. The passive reviewer and replacement answer receive a reduced view of the same evidence. They have no action tools. See the [harness comparison](../research/task-harness.md) for design trade-offs and the [recall audit](../research/orb-memory-recall.md) for the separate historical lookup path.

### Desktop input and recovery

[ADR 063](../decisions/063-desktop-input-evidence.md) separates the ability to enter reviewed text from the ability to rewrite an accessibility value. The Mac holds the caret, line and consent privately. The controller enforces model-selected limits and attaches delivery and recovery facts to each failed operation. The planner can reconsider unsent steps within the current scope. An uncertain dispatch permits only verification. A hidden transcript cannot certify downstream results.

Cascade retains bounded, ordered evidence across follow-ups. A tool-free readout and a separate reviewer distinguish a local edit, a dispatched key, a refusal and an observed result. Exhausted narration surfaces a turn problem without fabricating conversation history or disconnecting a working microphone. These records cannot be replayed as authority.

## Orb-only SQLite FTS5 context index and memory

**Which information can be recalled or rewritten?** · [Data flow · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    O["Orb turns and session entries"] -->|index history| I["context_records"]
    G["Goals, posts and comments"] -->|index content| I
    I -->|tokenize| F["context_fts · FTS5"]
    F -->|query hits| Q["Evidence search"]
    Q -->|References or no match| A["Voice and Main Agent"]
    U["USER.md · active library"] -->|select preferences| P["Preference context"]
    P -->|user context| A
    M["MEMORY.md"] -->|retrieved facts| A
    M -->|Idle| C["Tool-free consolidation"]
    C -->|Validated replacement| N["New memory generation"]
    N -->|Restore prior text| M
```

Search returns references into local history. An explicit subject lookup in the memory tool keeps up to the last eight matching lines in document order, subject to the visibility, sensitivity and context limits. This keeps corrections alongside earlier wording even when only an earlier line shares other query terms. Consolidation can replace memory text independently of user preferences.

[`Search`](../../apps/orbd/infrastructure/store/contextindex.go#L86) · [`memory/consolidate.go`](../../packages/core/memory/consolidate.go)

See [preference selection](../backend/application.md#preference-context-across-restarts) for how Orb bounds the context sent to the model.

`packages/core/memory` bounds passive `MEMORY.md` injection (`injectionLimit = 2000`) while `packages/core/contextindex` and `apps/orbd/infrastructure/store/contextindex.go` provide on-demand cold recall:

- **SQLite FTS5 bilingual index (`004_context_fts.sql`):** `orb.db` maintains `context_records` and FTS5 table `context_fts` (`unicode61` tokenizer over `title`, `body`, `files`, plus Go-generated overlapping CJK bigrams in `cjk`), indexing Orb's own `turn`, `entry`, `tool`, `diff`, `goal`, `post`, and `comment` records while demoting routine `noise` rows.
- **Grounded recall tools:** Exposes `recall_evidence` (optional voice tool) and `search_context` / `read_evidence` (Main Agent tools) returning `EvidenceRef` pointers (`goal_id`, `session_id`, `post_id`, `entry_start..entry_end`, `file_paths`) and explicit `{"found":false}` responses when no matching local record exists.
- **Strict `orb-only` boundary:** The index covers *only* sessions, Goals, turns, and Feed records initiated or resumed by Orb itself. Orb never mounts an external Obelisk database and never scans external coding agents' private history directories.
- **Tool-less memory consolidation (`packages/core/memory/consolidate.go`):** Idle `Consolidator` runs pass `Tools: nil`, compact only `MEMORY.md`, leave `USER.md` untouched, and keep the previous generation on disk for atomic `UndoStore` rollback.

## Data directory layout

Default location: `~/Library/Application Support/Orb` (overridden by `ORB_DATA_DIR`).

| Path under the data directory | Contents |
| --- | --- |
| `orb.db` | SQLite in WAL mode. Holds settings, sessions, entries, turns, notices, triggers, skills, facts, agent preferences, runtime tasks, gateway bindings, context search, board revisions and reader records. |
| `tasks.json` | Legacy task journal imported into `orb.db` at startup. |
| `sessions.json` | Legacy session journal imported into `orb.db` at startup. |
| `memory/` | Selectable libraries with `USER.md`, `MEMORY.md` and the prior `.docs-*` generation. |
| `borrowed.json` | Redacted MCP configuration and paths to borrowed skills and rules. |
| `watch-state.json` | Content fingerprints and excerpts for URL and path triggers. |
| `skills/` | Command definitions in `<id>/skill.json`, procedures in `<category>/<name>/SKILL.md` and pins in `autoload.json`. |
| `models/` | On-device speech models. Development builds also check workspace and sibling model paths. |
| `plugins/` | Installed plugins, the last 20 generations, `state.json` and `changes.json`. See the [plugin layout](../plugins/spec.md#2-folder-layout). |
| `surfaces/goals/<goal-id>/` | `goal.xml`, assets and server-owned `.state/` records for tasks, sessions, worktrees, comments and answers. |
| `surfaces/feed/<post-id>/` | `post.xml`, assets and server-owned `.state/` records for comments, answers and delivery. |
| `orbd.log` | Daemon log. |
| `orbd.json` | Local endpoint discovery record with the running binary’s build stamp. File mode is `0600`. |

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
3. **Daemon-hosted micro-frontend (`infrastructure/surface`, M2):** The desktop embeds the shells. A future companion could use the same surface data contract through an authenticated tunnel. See the [planned boundary](../operations/deployment.md#phase-2-remote-tunnel-security-boundary).
