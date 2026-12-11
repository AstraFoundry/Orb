# 029. Isolate goal branch sessions

## Status

Accepted

## Context

The ACP gateway's coordinator is scoped to an agent and owner. Orb uses the same local owner for its desktop clients and conversations. A slow coordinator turn could therefore delay unrelated goal branches. The dispatch gate also serialized branches sent to the same agent, even when their dependencies allowed concurrent work.

## Decision

- Reserve a fresh Orb session ID when a branch attempt is admitted, and save it on the branch before starting ACP. Ready branches run concurrently, including branches assigned to the same agent. The existing admission gate still attaches to live work, replays completed assignments, and defers branches with unfinished dependencies.
- Run each admitted branch turn in its own ACP process. New write sessions keep the existing worktree allocation when the working directory is a Git repository with a commit. A resumed turn uses the stored working directory and native session ID. Providers must advertise ACP load or resume to continue a closed worker.
- Require both the branch task ID and the exact session bound to that branch for continuation. A rerun or a new assignment without a session ID starts fresh. Legacy session bindings remain readable in history. A branch with a legacy binding can start a fresh session for a new assignment.
- Claim the worker session with a non-blocking per-user file lock before starting ACP. Another Orb process trying to use the same session receives a busy result. A watcher inherits the lock before the provider runs and keeps it until the old process group exits. Daemon recovery still verifies live turns independently. Loading a transcript does not resume an interrupted turn automatically.
- Attribute task activity, input, and permission requests to their actual sessions. Only the current receipt may update the branch it owns. Goal permission decisions answer the individual request in the task runtime. Reusable goal approval stays scoped to that goal, including when one receipt has branches in several goals.

## Consequences

A stalled branch and an unresponsive cancellation affect only that branch's process. Starting or continuing a worker pays an ACP startup cost. A provider without load or resume support can take a fresh assignment with the relevant context in its instructions.

## References

Orca creates a [separate session for a new worker](https://github.com/stablyai/orca/blob/c06459a8ae01ad0ef85b946c869cf5449a882263/src/main/runtime/rpc/methods/orchestration/structured-workers/orchestration-structured-worker-session.ts#L135-L177), rejects [competing worker dispatches](https://github.com/stablyai/orca/blob/c06459a8ae01ad0ef85b946c869cf5449a882263/src/main/runtime/orchestration/db/worker-dispatch/worker-terminal-claim.ts#L41-L57), and requires [proof that the previous owner exited](https://github.com/stablyai/orca/blob/c06459a8ae01ad0ef85b946c869cf5449a882263/src/shared/agent-session/lifecycle/leases/agent-session-lease-adjudication.ts#L186-L261) before replacing it. Orb follows the same ownership boundaries using its local child-process watcher and the operating system's file locks.
