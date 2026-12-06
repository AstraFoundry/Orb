# 007 — Voice-first SuperAgent harness

- Status: accepted
- Date: 2026-12-06
- Supersedes the single-process layout of [001](001-native-mygo-app.md) and [002](002-single-process-voice-cascade.md) where they conflict.

## Context

Phase 1 proved the loop end to end (speech → brain → Cursor over ACP → file → feed → spoken report), but the
core grew as one hand-written `application` package: the brain loop, the voice loop, sessions, feed and
triggers share one struct, the voice path is tied to one cascade, and everything dies with the window.

Two open-source projects now cover the same ground with tested designs, and Orb aligns with them instead
of inventing its own:

- **QwenAudio/qwen-audio-agent** — a realtime voice runtime: a replaceable Realtime Provider (native realtime
  models or local STT/LLM/TTS), an Orchestration Runtime of Tasks, permissions and delivery receipts, and a
  protocol-neutral `BackendPort` with ACP/A2A adapters. Read `docs/architecture/deep-dive.md`.
- **QwenLM/Qwen-Live-Harness** — a resident daemon plus a thin desktop Host over local WebSocket, background
  harness adapters, on-demand and live screen perception, Proactive audio/visual/time monitors, and local
  memory libraries with consolidation.
- **deepseek-ai/dsh-superagent-prototype** — a main agent that owns the conversation and plans, dispatching
  work to subordinate agents and collecting their results (master–slave scheduling).

Clones live in `.workspace/refs/` (`qwen-audio-agent`, `Qwen-Live-Harness`, `dsh-superagent-prototype`).

## Decision

Orb is a **voice-first SuperAgent harness**: voice is the main entry point, and one runtime mounts the
user's local agents through one protocol. It has five parts.

### 1. Main Agent — `packages/core/agent`

Orb's own reasoning agent with its own loop (the DeepSeek SuperAgent master). It understands intent,
keeps global context (conversation, memory, perception, the state of every task and session), plans, and
dispatches work across agents. It runs on any compatible LLM the user brings (BYOK) through the `llm.Model`
port: OpenAI-compatible (DeepSeek, Qwen/DashScope, OpenRouter, local Ollama/LM Studio), Anthropic, Gemini.

Unlike qwen-audio-agent, which has no reasoning agent between voice and backend, Orb's Main Agent sits
between them: the realtime layer hands it any request that needs work (`spawn_thinking`), and it decides
which agent(s) do what, in which order, and what to tell the user. It never blocks the conversation.

### 2. Agent Gateway — `packages/core/gateway`, adapters in `apps/orbd/infrastructure/gateway/*`

One protocol-neutral `BackendPort` (qwen-audio-agent's contract, in Go) for every mounted agent:
discovery and health, session create and resume, task submission and updates, cancellation, permission and
input requests, normalized event subscription. Adapters: **ACP** (primary; one coordinator session per agent
plus project sessions, as qwen-audio-agent's ACP adapter does), **A2A** (remote agents), and **native**
adapters for agents with their own protocol (e.g. Qwen Serve REST/SSE). Protocol details never leave the
adapter.

### 3. Realtime Interaction — `packages/core/realtime`, providers in `apps/orbd/infrastructure/realtime/*`

Voice is decoupled from the Main Agent. A `realtime.Provider` opens a session that takes audio (and
images) in and gives transcripts, speech and tool calls out. Providers: **cascade** (streaming ASR +
fast LLM + streaming TTS, the current on-device sherpa-onnx/Kokoro path) and **native realtime models**
(OpenAI Realtime, Qwen Omni/Audio Realtime, Gemini Live). The realtime layer owns turn-taking, barge-in,
the frontend tool contract (`spawn_thinking`, `update_agent_task`, `get_agent_task_status`,
`cancel_agent_task`, `respond_permission`, `get_current_time`, plus optional memory/recall/notes/reminder/
look-at-screen), and **delivery**: results wait for a safe window, and only a host playback receipt confirms
that the user heard them (accepted ≠ completed ≠ heard).

### 4. Context & Memory — `packages/core/perception`, `packages/core/memory`

Perception gathers context continuously: screen (on-demand snapshot to a visual sub-agent; optional live
feed at 1 fps 720p), the voice stream, and agent execution events. Memory keeps long-term context across
sessions and agents: Markdown scopes (`user` = directives, `memory` = facts) in selectable libraries, a
session-end extractor that consolidates what was missed, and retrieval for the Main Agent's context.

### 5. Always-on Runtime — `apps/orbd`

`orbd` is a resident local daemon (LaunchAgent; started by the Host when not running; single instance).
It owns the Main Agent, Gateway, Task manager, Realtime sessions, Perception, Memory and Proactive
(`packages/core/proactive`: time triggers and reminders, audio/visual monitors, URL/path watches,
event-driven reactions). It runs background tasks in parallel and keeps working with every window closed.

The **Host** (`apps/desktop`, the MyGo app) owns UI, permissions, microphone and speaker (voice-processing
AEC), and screen capture. It connects to `orbd` over the **Orb Client Protocol** (`packages/core/protocol`):
local WebSocket, token auth, JSON events and commands, binary audio frames, playback receipts. The UI keeps
consuming `application.State` and `application.Orb`; on the Host side `application.Orb` is implemented by a
protocol client, so pages do not change.

## Task model

A Task is a delivery receipt, not a mirror of an agent's internal graph (qwen-audio-agent §5):
`queued → running → (delegated → finalizing →) completed | failed | cancelled`. Admission is bounded per
owner; interruption never cancels accepted work; permission grants are `task`, `always` (this session) or
`reject`, never persistent backend rules; completion is spoken only from a final agent result.

## Consequences

- `packages/core/application` stops being the implementation. It keeps `state.go` and `facade.go` (the UI
  contract) and a projection that builds `State` from the runtime modules on the daemon side. The old
  `brain.go`, `voice.go`, `sessions.go`, `feed.go`, `triggers.go`, `cron.go` are replaced by the modules above.
- Infrastructure that serves the daemon moves to `apps/orbd/infrastructure`; capture/playback and screen
  capture stay in `apps/desktop/infrastructure`.
- Behavior is ported from the reference projects with their tests' intent; where Orb deviates (Main Agent,
  many agents instead of one backend, Go instead of Node), the deviation is written in the package doc.
- `packages/core` still imports only the standard library.
