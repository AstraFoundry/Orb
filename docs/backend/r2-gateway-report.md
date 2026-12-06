# R2 report — Gateway & Tasks

Checked 2026-12-06. Nothing under `apps/desktop/ui/` was edited. Not committed.

## Contract change

`gateway.SessionBinding` gained `PromptTurns int`. It counts accepted ACP coordinator rounds and is persisted with the binding (the daemon's JSON session journal picks the field up with no writer change). Zero means the next accepted round still receives the standing instruction prefix, including sessions saved before the field existed. Other adapters leave it at zero. `Port`, `Gateway`, and `task.Manager` signatures are unchanged.

## What was already in the tree

A previous pass had the protocol-neutral port, the registry and session registry, the task runtime (admission, permission bookkeeping, notification leases, restart recovery), and the ACP, A2A, and Qwen Serve adapters. That code compiled and matches the reference shape, so it stayed. This pass corrected the gaps below and added the tests.

## What changed in this pass

- A `gateway.EvDelegated` event releases the admission slot for every task, not only a pinned agent. The Main Agent blocks inside `Dispatch` while an ACP coordinator runs, and the adapter publishes delegation only after it has dropped the coordinator lease (`qwen-audio-agent` `docs/architecture/deep-dive.md` §7). `EvFinalizing` moves `delegated` to `finalizing` the same way. A plan update sets the one-line activity to the current step; a thinking signal clears it so the objective shows again.
- Shutdown no longer drops a result the worker already returned, and it does not mark an interrupt as a user cancel. A user cancel is still checkpointed as `cancelled`. Anything else left non-terminal is recovered on the next start: `cancelling` becomes `cancelled`, delegated or finalizing work with agents and sessions is reattached once, and queued or running work fails with `Orb restarted before this task could be recovered.` Reattach is not a replay of `Submit`.
- ACP coordinator prompts carry the standing instructions on rounds 1, 21, 41, … (`coordinator-instructions.mjs`, interval 20). The same text is published on the loopback MCP `initialize` when it fits 2 KiB. A continuation turn repeats the "send only, do not start" constraint on every round. The tool list now includes `session_cancel` beside list, start, send, and status.
- A2A does not advertise `WorkUpdates`. The reference adapter has task-state input and no steering method; `Update` returns `ErrUnsupported`.
- A Qwen Serve `turn_complete` with no `stopReason` is `end_turn`. `stopReason: cancelled` stays cancelled (`qwen-code-adaptor.ts`).

## Ported from

| Behavior | Source |
| --- | --- |
| `Port` surface, explicit unsupported operations, probe separate from submit | `server/src/backend/backend-port.mjs`, `availability.mjs` |
| One coordinator per owner, project sessions, FIFO lease that does not cover project execution, versioned continuation | `docs/architecture/deep-dive.md` §4, `backend/adapters/acp/coordinator-queue.mjs`, `session-registry.mjs` |
| Standing instructions and the 20-round prefix | `backend/adapters/acp/coordinator-instructions.mjs` |
| Task as a delivery receipt: `queued → running → (delegated → finalizing →) completed \| failed \| cancelled` | `docs/architecture/deep-dive.md` §5, `task/task-state.mjs` |
| Admission caps, restart recovery, no replay of a submitted turn | `task/task-manager.mjs`, `task/task-recovery.mjs` |
| Grants `task` / `always` / `reject`, 6-hour session TTL, rollback of a failed vote, no persisted backend rule | `task/permission-policy.mjs` |
| One renewable claim so two frontends do not present the same result | `task/task-notification-queue.mjs`, deep-dive §7 |
| A2A agent card, JSON-RPC, context id distinct from the remote task id, `input_required` | `backend/adapters/a2a/backend-adapter.mjs` |
| Qwen Serve capabilities, prompt receipt, SSE cursor, permission vote, mid-turn message | `packages/qwen-live-harness/src/adaptor/qwen-code-adaptor.ts` |

## Where Orb differs

- One registry mounts many agents. qwen-audio-agent has one backend behind the port. The Main Agent, not the ACP coordinator, plans across agents. `task.Execution.Dispatch` is that handoff.
- `Notified` and `Heard` are separate. Presenting a result does not mean the user heard it. qwen-audio-agent's queue uses `pending` / `delivering` / `delivered`. The lease is in memory; the two flags are checkpointed. `ClaimTTL` defaults to 30 seconds.
- Activity is one safe line, not a list of backend events. Permission detail is redacted and bounded.
- The ACP continuation stores Orb session ids. Directory and title stay on the session registry, which is checked before a continuation may send. An unknown or versionless continuation fails.
- A2A speaks JSON-RPC only. An https card cannot select an http endpoint. Images are `data:` parts. There is no streaming transport other than SSE on that same binding.
- The native adapter calls Qwen Serve's REST/SSE routes itself. It does not link `@qwen-code/sdk`. Sessions Orb did not create are not adopted from `session_list`.
- Scheduled reminders are not tasks here. That stays with proactive.
- `apps/desktop/infrastructure/acp` is still in the tree. `apps/orbd/internal/runtime/phase1.go` (R1) still imports it. The gateway adapter is the replacement.

## Tests

```text
cd packages/core && go test -race -count=1 ./gateway/ ./task/
cd apps/orbd && go test -race -count=1 ./infrastructure/gateway/...
```

Both passed, including the race detector. `go vet` is clean on those packages. `go test -count=0` also compiles `agent`, `realtime`, `llm`, `application`, and `apps/orbd/internal/...`.

Covered: registry probe (a broken agent stays mounted), session binding identity, secret redaction and the 2000-rune conversation tail, per-owner admission, delegation yielding a slot, plan and thinking activity, cancel of queued and running work, pinned `end_turn` versus `refusal`, permission `task` / `always` / `reject` with rollback, the 6-hour expiry, input answers, notification leases, restart recovery, ACP coordinator reuse and the round-21 prefix, project delegation through the loopback tools, A2A unary and SSE turns plus `input_required`, and Qwen Serve prompt, steer, resume, and permission vote.

`ORB_IT=1 go test -run TestLiveCursor ./infrastructure/gateway/acp/` passed in 33s. Cursor came up `ready` and the prompt returned `end_turn` with text containing `pong`.

## Gaps

- ACP drivers that cannot take a client MCP server (OpenClaw's native session tools, and the per-agent profile notes in `backend/adapters/acp/drivers/`) are not ported. HTTP MCP is the coordinator tool path.
- No live A2A agent and no live `qwen serve` were probed. Those adapters are covered by fixtures.
- The reference ACP continuation also embeds project directory and title in the token. Orb resolves those from the session registry instead.
- Driver-specific auth prompts (Kimi's login hint, Gemini's Antigravity message) still come from the generic health mapping: missing binary, JSON-RPC auth required, or a broken session. The old desktop connector had the longer product sentences.
