# R4 report — Main Agent and LLM

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Not committed.

## Contract change

`packages/core/llm` only. `Message` and `Delta` gained `ProviderState []byte`.

Adapters store opaque assistant-turn state there and replay it on the next request: DeepSeek `reasoning_content` / `reasoning_details`, Claude thinking blocks and their signatures, Gemini parts including thought signatures. Callers pass it back with the assistant message. It is not a user-visible field and must not be logged. No field in `gateway`, `task`, `realtime`, or `protocol` was changed.

## What landed

| Path | Role |
| --- | --- |
| `packages/core/agent` | Main Agent loop: context, `dispatch_agent`, synthesis, `task.Worker` |
| `packages/core/llm` | Profile registry. No implicit default model |
| `apps/orbd/infrastructure/llm` | Republic `ChatModel` for every profile (chat, streaming, tool calls). The hand-written `openai`, `anthropic`, `gemini`, and `internal/wire` adapters were deleted once this adapter passed their tests |
| `apps/orbd/infrastructure/keychain` | Login-keychain passwords. Replaces `apps/desktop/infrastructure/keychain` |
| `apps/orbd/infrastructure/llm` | Registry factories. Replaces `apps/desktop/infrastructure/brain` |

`spawn_thinking` stays the realtime admission tool (R3). It calls `task.Manager.Submit` and returns the receipt without waiting, matching `server/src/frontend/tools/spawn-thinking-tool.mjs`. Unpinned tasks then run `Agent.Run`. A pinned `SubmitOptions.Agent` bypasses the Main Agent and goes straight to that port.

## What was ported

**Dispatch shape — DeepSeek `prompts/orchestrator.md` and `src/executor/dsh.ts`.** The Main Agent owns the user objective, sends self-contained assignments to subordinate agents, and writes the final handoff from their reports. Independent assignments in one model turn run together. Assignments for the same agent stay ordered, because one ACP coordinator can be shared. A repeated assignment reuses the report from this task instead of starting the work again. The GitHub ticket machine, worktrees, and policy router were not ported; those are deployment-specific.

**Admission and dialogue — qwen-audio-agent.** `spawn_thinking` does not wait for the work. The conversation handed to a new session is the bounded snapshot captured at admission (`work-conversation-context.mjs`, 2,000 characters, already applied by `task.Manager.Submit`). It is reference dialogue, not a second history and not extra work. Continuing a known project session sends that session's continuation token and working directory instead of the dialogue again. Only `end_turn` is a successful subordinate result (`deep-dive.md` §7). Refusal, cancellation, and other stop reasons become a failed dispatch.

**Admission slot — `deep-dive.md` §7.** The first `dispatch_agent` call that actually submits a turn calls `Execution.Delegate()`. The receipt moves to `delegated` and releases its slot while that turn runs, so a later task can start. A direct answer never delegates, and it holds the slot until it returns. Final text calls `Execution.Finalize()` (`delegated` or `running` → `finalizing`) and is the only completion payload. Playback remains the realtime delivery queue: the worker does not speak.

**Context — Qwen-Live-Harness `src/memory/tools.ts` and `src/orchestrator/live-session.ts`.** Memory and observations are data in the user snapshot, not instructions. Memory is one `Retrieve` on the objective (standing preferences plus ranked facts). A retrieval error is logged and omitted; the objective still runs. Perception text is capped. The snapshot also lists mounted agents, the owner's project sessions (not coordinator or other owners' sessions), and the owner's recent task receipts. The system prompt tells the model to answer from what it has, to avoid relaying the snapshot wholesale, and to treat tool-call text as private planning. Only the final tool-free message becomes `task.Result`.

**Models.** Chat, streaming, and tool calls go through Republic `ChatModel`. The adapter still reassembles indexed tool calls and replays `ProviderState` (thinking signatures Claude and Gemini reject a follow-up without). Keys are read at request time from `Profile.KeyRef` (`brain/<provider>` on service `si.astrafoundry.orb`) and passed as `ProviderConfig.APIKey`; Republic environment variables are not read. A profile that still says `brain/deepseek-shared` is rewritten to `brain/deepseek` on startup; `Lookup` does not read the old shared service. Empty `KeyRef` is allowed for a local server. Secrets are not logged. Redirects are refused so a key cannot follow to another host.

The planning cap is eight dispatch rounds, then one synthesis round with tools removed. A tool call on that round fails the task. Eight is the batch cap for one turn as well.

## Where Orb differs

The Main Agent sits between voice and many mounted agents. qwen-audio-agent has no model in that position: its coordinator is the backend. DeepSeek's orchestrator routes tickets; it does not plan across a voice gateway.

`gateway.Port.Submit` blocks until the subordinate turn ends. qwen's coordinator ends its own turn and lets project sessions continue. Orb still releases admission when the turn is submitted, then waits for the report before synthesis. That wait is the DeepSeek handoff, not a second admission hold.

There is one tool, `dispatch_agent`, rather than qwen's session MCP tools or DeepSeek's `orchestrator_route`. Protocol details stay in the gateway adapters.

`spawn_thinking` takes an objective and no `input_refs`. The task receipt has no images, so the Main Agent does not forward any. The model port can send PNG/JPEG when a caller puts them on `llm.Message`.

Memory is retrieved once, at the start. Qwen's realtime session can call `omniretrieve` again later. This loop does not.

## Tests

```sh
cd packages/core && go vet ./agent/ ./llm/ && go test -race -count=1 ./agent/ ./llm/
cd apps/orbd && go vet ./infrastructure/llm/... ./infrastructure/keychain/ && go test -count=1 ./infrastructure/llm/ ./infrastructure/keychain/
```

Both passed.

`agent` covers the voice path (spawn_thinking admission, parallel dispatch, session continuation, interrupt leaving the task running, file and link artifacts) and the worker invariants: delegation releases the slot, a direct answer does not, a non-`end_turn` stop cannot be reported as success, cancel aborts the subordinate turn, the ninth model round cannot dispatch, and a memory error stays out of the prompt.

`llm` registry tests reject duplicate, blank, and unknown profiles. Adapter tests use `httptest` for OpenAI, Claude, and Gemini: tool-call assembly order, image parts, auth headers, thinking replay, truncated streams, and redirect refusal. `apps/orbd/infrastructure/llm/live_test.go` is the `ORB_IT=1` replacement for `infrastructure/brain`. It was not run here.

## Gaps

- No image references on `spawn_thinking` or `task.Task`. Adding them is a realtime/task contract change.
- No second memory lookup inside the planning loop.
- `packages/core/application/brain.go` is still the Phase 1 facade loop. The daemon composition root already passes `Agent.Run` as `task.Config.Worker`. Removing the facade loop belongs to that integration.
