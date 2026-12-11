# ADR 017: Dispatch gate for goal branches

## Title

The Main Agent may submit a goal branch only when the goal book admits it.

## Status

Accepted

- Extends [ADR 010](010-superagent-owned-goals.md) and [ADR 007](007-voice-first-superagent-harness.md).

## Context

A new voice turn or a new comment starts a new Main Agent run. The previous run deduped only the exact `dispatch_agent` arguments, and only inside that run. A reworded instruction, or the same instruction in the next run, submitted the work again. `prepareBranch` also wrote `running` even when the branch was already done, and `DependsOn` was stored but not enforced. Two concurrent runs could both pass a check-then-save on the goal file. A cancelled run returned before it recorded the branch, so the branch stayed `running`.

`task.Task` is the outer delivery receipt (ADR 007). The branch ledger is the goal's tasks. Those already live in `.state/tasks.json`. A second database of plans would split the book the UI already reads.

## Decision

1. **The ledger stays `domain.GoalTask`.** `DispatchKey` fingerprints the agent and the normalized instruction. `Attempt` counts real submissions and fences a late settle. `Receipt` is the outer task id of the latest attempt. No new table.
2. **`goal.Admit` is the gate.** It returns `start`, `replay`, `attach`, or `wait`. A live `queued` or `running` branch attaches. A branch that is `needs-you` or `waiting-external` attaches. `done` replays the stored outcome when the key matches; a different key continues only when the call names `task_id`; a title match without `task_id` replays and tells the model to pass `task_id` or set `rerun`. `failed` and `cancelled` replay until the instruction changes or `rerun` is set. A `queued` or `running` branch whose receipt is empty or no longer live was interrupted and starts again, so a crashed receipt does not need a reconciler. `rerun` on a finished branch starts it again.
3. **Dependencies.** A start applies `DependsOn` and `ValidateGraph` (missing, self, repeated, and cyclic dependencies). If any dependency is not `done`, the verdict is `wait`: the branch is saved as `queued` with no new attempt and an empty receipt, and the reason names a failed or cancelled blocker. In one batch, a wait whose blockers are all being started in that batch runs in a later wave, after those blockers are recorded.
4. **Only `start` submits.** Replay returns the stored outcome and artifacts with `replayed: true`. Attach returns the branch id, status, and reason. Wait returns `waiting_on`. The prompt says the same thing in a sentence; the gate is the guarantee.
5. **Fencing.** A settle that carries an `attempt` other than the one stored is `ErrStale` and changes nothing. `finishBranch` passes the attempt it started and skips a stale result.
6. **Atomic book.** `goal.Memory` and orbd's `GoalBook` hold one lock across the read, the decision, and the save for admit and the other goal writes.

## Goal-level reuse

The gate is per goal. After the last branch finishes, the goal is `completed` and `ListActive` hides it. The next run cannot see those branches, so it opens a new goal with the same title and submits the work again.

1. **Recent goals.** `ListRecent` returns the owner's goals that settled at or after `since`, newest first. Settled means `completed`, or `needs-you` with a failed branch. Muted and user-archived goals stay hidden. `goalSnapshot` keeps the active goals (up to 8) and appends up to 4 settled goals from the last 24 hours that are not already listed, with the goal's status and each branch's id, title, status, outcome, `depends_on`, and attempt.
2. **attach_goal accepts a recent completed goal.** The goal is not user-archived. Attaching a request leaves it completed. Status is derived from branches when a branch starts again.
3. **open_goal reuses a same-outcome goal.** If an active or recent goal of this owner has the same title after `FoldTitle` (trim, collapsed whitespace, case fold), `open_goal` does not create one. It attaches the current request, marks the goal opened in this run, and returns `{"goal_id", "existing": true, "reason": "A goal for this outcome already exists; its branches and results are in active_goals."}`.
4. **Lenient ids.** A `depends_on` entry that is not a branch id but equals a branch title on the goal (`FoldTitle`) resolves to that id. A `goal_id` that is a branch id resolves to its goal when that goal was opened or attached in this run. A missing `branch` object is an error that says what to pass. It does not create a branch.

## Concurrent requests

Two requests can arrive while the first is still planning. The branch gate cannot see them yet, because each run chooses its own branch title.

1. **Join an identical in-flight request.** `task.Runtime.Submit` for unpinned work (`Agent` empty) returns the oldest non-terminal task of the same owner whose objective matches after trim, collapsed whitespace, and case fold. The returned task has `Joined` set. `Joined` and the conversation audiences are process memory; they are not stored. A pinned submission (`Agent` set) still gets its own receipt, and an unpinned submission does not join a pinned task. A terminal task is not joined. The join is logged at debug with the task id only.
2. **Every joined caller still receives the result.** Voice keeps one audience per conversation on the receipt. Each audience claims and hears the result on its own; the receipt is marked heard only after every audience has heard it, so two conversations that joined one task both speak it. A joined comment, answer, or review posts that result into its own thread when the task finishes. A joined trigger is recorded in memory and publishes its own feed item from the same receipt; it does not replace the trigger that started the task.
3. **One planner per goal at a time.** Different wording is a different task. When a run attaches a goal, or opens one that already exists, it takes an in-process lease for that goal before the tool result is built. The lease is held until that run's dispatch batch for the goal has admitted its branches, and every lease is released when the run ends. Admission is enough to release: the next run reads the branches while those agents are still working. A second run that needs the same goal waits on the run's own context. Leases are acquired in goal-id order. If a run needs a goal whose id sorts before one it already holds, it releases the leases it holds and acquires the set in order, so two runs that attach goals in opposite orders cannot deadlock. Once the waiter holds the lease, `attach_goal` and an existing `open_goal` include the goal's current branches (id, title, status, outcome). Dispatching one of those titles hits the branch gate, which attaches a live branch or replays a finished one instead of submitting it again.

## Consequences

- The same assignment is not submitted twice across runs. A continuation has to name `task_id` and change the instruction, or set `rerun` when the user asked to redo the branch.
- A branch left `running` or waiting on a permission from a dead receipt can start on the next admit. Its attempt increases, so old events cannot overwrite it. [ADR 029](029-goal-branch-session-isolation.md) defines when it may reuse its session.
- Dependent work does not start until its blockers are `done`. A failed blocker keeps the downstream branch queued and the goal in `needs-you`.
- Title identity is whitespace-collapsed and case-folded, and an unsettled branch wins over a settled one with the same title. Two branches that fold to the same title are one branch unless the call names `task_id`.
- A repeated request can see a goal that finished in the last 24 hours. Opening the same title attaches to that goal, and dispatching the same branch title replays instead of submitting.

## Alternatives considered

- **A workflow script runtime** (DeepSeek Harness Team's script VM, or pi-dynamic-workflows). Rejected: the plan would live in one run's context and the next voice turn would write it again. pi-dynamic-workflows is not used.
- **New SQLite tables for claims.** Rejected: `.state/tasks.json` is already the branch ledger, and `task.Task` must stay the outer receipt.
- **Prompt-only dedupe.** Rejected: the model is not the guarantee. The prompt is a hint.

## References

- DeepSeek Harness Team task graph and claim rules, ported as behavior: `packages/team/agent-team/src/task-graph.ts` at commit `da0d984`, MIT. `goal.ValidateGraph` keeps that validator's rejection of missing, self, repeated, and cyclic dependencies. Orb does not take the TypeScript runtime.
- Claude Code workflow replay rules, borrowed as behavior only (same assignment returns the stored result; an explicit redo runs again). The source is proprietary and was not copied.
- pi-dynamic-workflows 1.0.1 was reviewed and not used.
- [ADR 007](007-voice-first-superagent-harness.md), [ADR 010](010-superagent-owned-goals.md).
