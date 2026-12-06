# Architecture

Orb runs as **one native Go process** on macOS (Apple silicon). There is no webview, no Electron shell, no Node runtime, and no Python sidecar.

## Context diagram

```text
                       +-------------------------------------------------------+
                       |                     Orb (Go process)                  |
                       |                                                       |
  Mic / Speaker <----->|  infrastructure/{audio,hearing,speech}  (planned)     |
  (VoiceProcessingIO)  |        |                                              |
                       |        v                                              |
  User (UI) <--------->|  apps/desktop/ui (MyGo FSD)                           |
                       |        |                                              |
                       |        v                                              |
                       |  ui/shared/runtime.Store                              |
                       |        |  Snapshot() / Subscribe() / actions          |
                       |        v                                              |
                       |  packages/core/application.Orb (facade + use cases)   |
                       |        |  ports (ports.go)                            |
                       |        +------------------+------------------+--------+
                       |        |                  |                  |        |
                       |        v                  v                  v        |
                       |  infrastructure/acp   infrastructure/brain   store,   |
                       |  (stdio NDJSON v1)    (DeepSeek SSE)         borrow,  |
                       |        |                  |                  watch,   |
                       +--------|------------------|------------------|--------+
                                |                  |                  |
                                v                  v                  v
                     Local ACP agents       DeepSeek / API     ~/Library/Application
                     (1 proc/session)       (HTTPS + keychain) Support/Orb/orb.db
```

## Module and layer stack

The Go workspace (`go.work`) contains two modules:

1. **`packages/core`** (`orb.local/core`) — depends only on the Go standard library.
   - `domain`: entities and value types (`Agent`, `Session`, `Entry`, `Turn`, `Voice`, `FeedItem`, `Trigger`, `Skill`, `Fact`, `Borrowable`).
   - `application`: the `State` snapshot, the `Orb` facade (`facade.go`), port interfaces (`ports.go`), and use cases (in progress).
2. **`apps/desktop`** (`orb.local/desktop`) — imports `orb.local/core`, MyGo (`github.com/egoist/mygo`), Sunbeam (`github.com/AstraFoundry/design/packages/mygo`), and concrete drivers.
   - `ui`: native GPU-drawn interface organized by Feature-Sliced Design (`app`, `pages`, `widgets`, `features`, `entities`, `shared`). Talks to core only through `ui/shared/runtime.Store`.
   - `bootstrap`: composition root (`bootstrap/app.go`, `bootstrap/core.go`). Wires adapters, opens the main or onboarding window, installs the menu bar item, and registers the global shortcut (`Alt+Space`).
   - `infrastructure`: concrete implementations of `application` ports:
     - `acp` — ACP v1 stdio connector (`github.com/coder/acp-go-sdk`), launch catalog, process groups, env scrubbing, event bus.
     - `brain` — streamed OpenAI-compatible chat completions (default: DeepSeek `deepseek-flash`, thinking disabled, keep-alive HTTP/2).
     - `store` — pure-Go SQLite (`modernc.org/sqlite`) in WAL mode with embedded SQL migrations.
     - `borrow` — scans `~/.claude`, `~/.codex`, `~/.cursor`, `~/.gemini`, `~/.config/opencode`, `~/.kimi-code`, and `~/.qwen`; redacts and moves secrets to the keychain.
     - `watch` — HTTP URL and filesystem path fingerprinting with diff excerpts in `watch-state.json`.
     - `skills` — loads `<data>/skills/<id>/skill.json`, mounts borrowed `SKILL.md` directories, runs scripts with a JSON envelope, delegates learning to a mounted agent.
     - `keychain` — reads and writes generic passwords via `/usr/bin/security`.
     - `datapath` — resolves Orb's data directory (`ORB_DATA_DIR` or `~/Library/Application Support/Orb`).
     - `audio`, `hearing`, `speech` (planned) — duplex voice I/O with macOS VoiceProcessingIO AEC, sherpa-onnx streaming Paraformer + Silero VAD, and Kokoro TTS with macOS `say` fallback.

## Voice loop and barge-in sequence

The planned in-process voice cascade runs inside the Go binary:

```text
Mic (16 kHz mono float32, macOS VoiceProcessingIO AEC)
  -> Silero VAD + streaming Paraformer bilingual zh-en (sherpa-onnx)
  -> End-of-turn (300-800 ms pause + turn classifier / punctuation heuristic)
  -> DeepSeek deepseek-flash (streamed, thinking disabled, warm connection)
  -> Clause chunker
  -> Kokoro TTS (24 kHz mono float32; en af_sarah, zh multi-lang; macOS say fallback)
  -> Speaker (same VoiceProcessingIO unit for AEC reference)
```

Preemptive generation starts the LLM stream at the VAD pause and cancels it if the user resumes speaking.

### Barge-in sequence

```text
User speaks (>= 200 ms, not a backchannel) while VoicePhase == speaking
  1. AudioDuplex.Flush() drops queued speaker PCM immediately.
  2. Application cancels the in-flight Brain.Stream and Speech.Speak contexts.
  3. Turn.Spoken stays at the byte offset actually heard; Turn.Interrupted = true.
  4. HearingStream keeps capturing the user's new utterance.
  5. When the new utterance ends, Brain starts a new turn with the truncated
     assistant prefix in context.
  6. Running ACP sessions are NOT cancelled by barge-in.
```

Short blips under 200 ms and backchannels (`嗯`, `mm`, `uh-huh`) do not trigger barge-in.

## Fast-talker / slow-thinker flow for ACP tasks

Orb never blocks a voice turn waiting on a mounted coding agent.

```text
User: "Ask Codex to fix the flaky upload test"
  |
  v
Brain calls tool open_session(agent="codex", prompt=...)
  |
  +---> Agents.Start() spawns one codex-acp child process in its own process group
  |     and returns immediately with an Orb SessionID.
  |
  +---> Brain speaks a one-line acknowledgement ("Codex is on it.") and returns
  |     to listening. The user can keep talking or barge in.
  |
  v (background, asynchronous)
codex-acp streams session/update notifications -> AgentEvent channel:
  - AgentEntry       -> appended to session timeline (visible on session page)
  - AgentPermission  -> session becomes Waiting; FeedNeedsYou card created;
                        Orb speaks the question when allowed by proactivity
  - AgentTurnEnded   -> session becomes Idle; FeedSessionDone card created;
                        when Orb is idle and user is silent, Orb speaks a
                        one-sentence report as a new turn (Balanced/Eager)
```

Cancelling a voice reply (`Orb.Interrupt`) only stops speech. Stopping a coding task requires an explicit session cancel (`Orb.Cancel` or saying "stop that session"), which sends ACP `session/cancel`.

## State updates and concurrency

- Facade methods on `application.Orb` return quickly. Long-running operations run in goroutines with `context.Context` cancellation.
- State mutations publish through one hub that coalesces notifications to `Subscribe` listeners.
- `ui/shared/runtime.Store` receives change notifications on any goroutine, coalesces them, and dispatches one main-thread refresh (`mygo.RunOnMain`) that fetches a fresh immutable `application.State` snapshot and invalidates open windows.
- Live audio meters bypass `State` snapshots: the Orb widget reads `Orb.Levels()` directly per animation frame.

## Data directory layout

Default location: `~/Library/Application Support/Orb` (overridden by `ORB_DATA_DIR`).

```text
~/Library/Application Support/Orb/
├── orb.db              # SQLite database (WAL mode): settings, sessions, entries, turns, feed, triggers, skills, facts, agent_prefs
├── borrowed.json       # Redacted record of borrowed MCP servers, mounted skill paths, and rules
├── watch-state.json    # Last content fingerprints and excerpts for URL and path triggers
├── skills/             # Orb-authored skills (<id>/skill.json and runnable scripts)
└── models/             # On-device speech models (planned; dev falls back to Arion/workspace model paths)
```

Secrets are never written into this directory. Orb reads DeepSeek's key from the macOS keychain (`codex-deepseek-api-key` / `steven`) and stores its own keys and borrowed secrets under service `si.astrafoundry.orb`.

## Phase 2 boundary: cloud steward (planned)

Phase 1 is strictly local. Two boundaries are kept clean so a future cloud steward can mount the local Mac without rewriting core logic:

1. **Application facade (`application.Orb`).** The UI talks only to this interface (`Snapshot`, `Subscribe`, actions). A remote client or cloud steward can drive the same facade over a transport adapter.
2. **Agent transport (`application.Agents`).** The domain stores Orb's own `SessionID` alongside the agent's ACP `RemoteID` and never leaks PIDs or stdio handles. Swapping local child-process stdio for a tunneled stream keeps the session registry, permission policy, and event mapping intact.
