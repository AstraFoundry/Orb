# ADR 018: Live timelines for branch sessions

## Title

A goal's workflow canvas can watch each branch agent's session live. The view is read-only.

## Status

Accepted

- Amends [ADR 010](010-superagent-owned-goals.md) for read-only viewing. The user still never talks to a sub-agent.

## Context

Branch work runs through the agent gateway. The desktop only received `task.Task.Activity` and a `domain.GoalTask.SessionID`. Nothing recorded the session's events, so `Orb.Timeline` was empty for a branch session: orbd's `timeline` command calls `application.App.Timeline`, which only knows sessions that App opened itself.

The Goals page needs those events: the instruction Orb submitted, the agent's message as it streams, its plan, tool calls and their states, a permission it waits on, and how the turn ended. The page refetches a timeline when that session's `UpdatedAt` changes.

## Decision

1. **One journal projects gateway events.** `packages/core/session/journal` subscribes once to the gateway registry (the registry already subscribes to every port) and records each `Submit` or `Update` instruction before the port runs it. The projection is the timeline the UI already renders:
   - `EntryUser` (`By: "orb"`) for each instruction.
   - `EntryAgent` updated in place while `EvText` streams. A new turn starts a new entry.
   - `EntryThought`, one per thinking stretch. Text stays empty unless an adapter reports it.
   - `EntryTool` updated in place by tool id. Diffs are kept only when an adapter reports them.
   - `EntryPermission` while the agent asks, with `Answer` set when the request resolves.
   - `EntryStatus` for the stop reason or a one-line failure. A plan is not an entry; it is stored on the session.
2. **The session row is part of the snapshot.** Each branch session appears in `State.Sessions` with the gateway session id, agent, title, status (`starting`, `working`, `waiting`, `idle`, `failed`), activity, plan, pending permission, and problem. `UpdatedAt` moves when the timeline or those fields change. Goal details already list branch session ids (`taskSessionIDs` in `apps/orbd/infrastructure/surface/goals.go`), and the desktop matches `State.Sessions` by those ids.
3. **Streaming snapshots coalesce.** Text, thought, tool, and plan events publish at most about four times a second per session. The end of a turn, a failure, and a permission are published immediately, including the latest streamed text.
4. **The journal has its own tables.** `branch_sessions` and `branch_entries` (`006_branch_journal.sql`) survive a restart. They are not the Phase 1 `sessions` and `entries` tables: `App.load` resets every non-closed row there to idle. A session keeps the newest 400 entries. Agent text is capped at 12,000 runes. Transcript text and instructions are not logged at info level.
5. **A session shared by several branches has one timeline** with one `EntryUser` per instruction.
6. **Watching is not addressing.** This relaxes ADR 010 only for read-only viewing from the goal's workflow canvas. The user still does not prompt, steer, mention, or answer a sub-agent.

Durability follows Qwen Live Harness's `SessionJournal` (one session, monotonic sequence, keep the newest records, reload on open). The in-place rows follow `application.mergeEntry`, because the UI reads a projection and `EvText` is already accumulated text. Qwen's journal appends every raw event and does not update a message in place.

## Consequences

- The workflow canvas and the read-only session page stay in step with the gateway without a second task model.
- A restart shows the same timeline, capped at the newest 400 entries.
- Snapshot traffic from a streaming agent stays bounded, and the final state of a turn is not delayed by that bound.
- ADR 010's "no session page" rule now allows this read-only page and still forbids talking to the sub-agent.

## Alternatives considered

- **Write branch rows into the Phase 1 `sessions` and `entries` tables.** Rejected: `App.load` would mark them idle and clear the plan, activity, and pending permission.
- **Store Qwen's append-only event log and project it on read.** Rejected for the hot path: the UI contract is already `domain.Entry` updated in place. The journal stores that projection and keeps Qwen's retention and reload behavior.
- **Push a snapshot on every text chunk.** Rejected: chunks arrive many times a second, and the page only needs `UpdatedAt` to change.

## References

- [ADR 010](010-superagent-owned-goals.md)
- Qwen Live Harness `server/src/session/session-journal.mjs`
- `packages/core/application/sessions.go` (`mergeEntry`)
- `apps/orbd/infrastructure/surface/goals.go` (`taskSessionIDs`)
