# Refactor plan: voice-first SuperAgent harness

Read [ADR 007](../decisions/007-voice-first-superagent-harness.md) first, then the contracts in
`packages/core/{llm,gateway,task,realtime,protocol}` and the package docs of `agent`, `memory`,
`perception`, `proactive`. Reference sources are cloned under `.workspace/refs/`:
`qwen-audio-agent` (read `docs/architecture/deep-dive.md`, `server/src/{backend,task,voice,orchestration,memory,delivery}`),
`Qwen-Live-Harness` (read `README.md`, `packages/qwen-live-harness/README.md` and `src/{adaptor,realtime,proactive,memory,orchestrator,subagents}`),
`dsh-superagent-prototype` (main/sub-agent dispatch).

## Rules for every workstream

- **Port, don't invent.** For each behavior, find how the reference does it and port the design (state
  machines, invariants, cadences, prompts' intent, tests' intent) to Go. Cite the reference file in the
  package doc or a comment. Where Orb deliberately differs (Main Agent between voice and agents; many agents;
  Go), say so in the package doc.
- **Replace the hand-written Phase 1 code**, don't wrap it: `packages/core/application/{brain,voice,sessions,
  feed,triggers,cron,clauses,speak,skills,hub,app}.go` go away as their replacements land. Keep
  `application/state.go` and `facade.go` (the UI contract; additive fields only, tell the lead).
- `packages/core/**` imports only the standard library. Adapters live in `apps/orbd/infrastructure/**`
  (daemon side) or `apps/desktop/infrastructure/**` (host side: audio capture/playback, screen capture).
- Never edit `apps/desktop/ui/**`. Do not commit. Touch only your workstream's paths; when you must touch a
  shared file (go.mod, go.work), keep the change minimal and run `go mod tidy`.
- Tests: unit tests with fakes for every package; `ORB_IT=1` integration tests against real agents/models on
  this Mac. `go vet` and `go test` must pass in every module you touched.
- Write `docs/backend/<workstream>-report.md`: what you ported from where, what differs, test results, gaps.

## Workstreams and ownership

| ID | Engine | Owns |
| --- | --- | --- |
| R1 Runtime | codex | `apps/orbd/**` (new Go module `orb.local/orbd`, added to go.work): daemon main, single instance, LaunchAgent install/uninstall, config + data dir, composition root, protocol server; `packages/core/protocol` (server/client helpers, codec); `packages/core/application` projection (`State` built from the runtime modules, facade commands routed to them); `apps/desktop/infrastructure/orbclient` (implements `application.Orb` over the protocol, plus audio in/out and screen-snapshot actions using the host adapters); `apps/desktop/bootstrap` + `main.go` wiring to start/connect to orbd. Integrates the other workstreams last. |
| R2 Gateway & Tasks | codex | `packages/core/gateway` (registry, probe, router, session registry with persistence port), `packages/core/task` (Manager: admission, states, permission policy with task/always/reject grants, notification queue, recovery after restart), `apps/orbd/infrastructure/gateway/{acp,a2a,native}` — move `apps/desktop/infrastructure/acp` here behind `gateway.Port` with qwen-audio-agent's coordinator/project session model; A2A JSON-RPC client; a native adapter for Qwen Serve (REST/SSE) per Qwen-Live-Harness. |
| R3 Realtime | cursor | `packages/core/realtime` runtime (session runtime per connection: input arbitration, barge-in, frontend tool contract execution against `task.Manager`, delivery queue with safe insertion windows and playback receipts), `apps/orbd/infrastructure/realtime/{cascade,openai,dashscope,gemini}` — cascade wraps the existing sherpa-onnx hearing + Kokoro speech (move `infrastructure/{hearing,speech,models}` to orbd) + a fast `llm.Model`; native providers for OpenAI Realtime, Qwen Omni/Audio Realtime (DashScope), Gemini Live. |
| R4 Main Agent & LLM | cursor | `packages/core/agent` (loop, global context assembly, planning, dispatch tools over gateway + task, result synthesis, the spawn_thinking handler), `packages/core/llm` (registry), `apps/orbd/infrastructure/llm/{openai,anthropic,gemini}` — move/replace `infrastructure/brain`; keychain-backed keys (move `infrastructure/keychain`). |
| R5 Context, Memory, Proactive | codex | `packages/core/{memory,perception,proactive}`, `apps/orbd/infrastructure/{memory,perception,proactive}` — memory libraries and session-end consolidation; perception via host `screen.snapshot` action + visual sub-agent on a vision `llm.Model`, live-feed mode; scheduler/reminders/monitors/watches (move `infrastructure/watch`), feed items. Moves `infrastructure/{store,borrow,skills}` to orbd and keeps them working. |

Order: R2 and R4 define the APIs R3 and R5 call; all five start together against the committed contracts
and fakes. R1 integrates when the others report.
