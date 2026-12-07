# Backend

Orb's backend follows **Domain-Driven Design (DDD)** in Go across three workspace modules: `packages/core` (`orb.local/core`) for pure domain and application logic, `apps/orbd` (`orb.local/orbd`) for the resident daemon and infrastructure adapters, and `apps/desktop` (`orb.local/desktop`) for the desktop host composition root and client bridge.

## Documents

- [`orb-backend-plan.md`](orb-backend-plan.md) — Phase 1 implementation plan, ownership table, and key technical decisions.
- [`domain.md`](domain.md) — `packages/core/domain` vocabulary and invariants.
- [`application.md`](application.md) — `packages/core/application` (`State`, `Orb` facade, `ports.go`, and use cases).
- [`infrastructure.md`](infrastructure.md) — `apps/desktop/infrastructure/*` adapters and `apps/desktop/bootstrap` composition root.
- [`interfaces.md`](interfaces.md) — how the Go facade replaces HTTP controllers in Phase 1 and defines the Phase 2 remote boundary.
- [`api-conventions.md`](api-conventions.md) — facade/port contracts, error handling, ACP wire rules, and skill JSON envelopes.
- [`database.md`](database.md) — SQLite (`orb.db`), migrations, and ID conventions.
- [`logging.md`](logging.md) — `log/slog` structured logging and secret/audio redaction rules.

## Dependency rule

```text
apps/desktop/bootstrap       (host composition root: wires orbclient, AudioDuplex, FeedBridge)
        |
        +---> apps/desktop/ui/*              ---> packages/core/{application,domain,surface}
        v
apps/orbd/internal/runtime   (daemon engine: wires store, ACP worktrees, factory, surface, lookout)
        |
        +---> apps/orbd/infrastructure/*     ---> packages/core/*
        v
packages/core/application    ---> packages/core/domain   (Go standard library only)
```

- `packages/core` imports only the Go standard library.
- `apps/orbd/infrastructure/*` implements the daemon ports (`store`, `gateway/acp`, `gateway/worktree`, `realtime/factory`, `surface`, `proactive`, `memory`).
- `packages/core` never imports `apps/orbd` or `apps/desktop`.

## Runtime architecture (M0–M3)

- **SQLite convergence (`apps/orbd/infrastructure/store`):** `orb.db` runs in WAL mode (`modernc.org/sqlite`) with migrations `003_runtime_convergence.sql` (`runtime_tasks`, `gateway_sessions`) and `004_context_fts.sql` (`context_records`, `context_fts`), importing legacy JSON journals via `ImportLegacyJournals` and supporting `task.Reattach`.
- **Realtime factory and full-duplex arbitration (`apps/orbd/infrastructure/realtime/factory`, `packages/core/realtime/arbitrator.go`):** `factory.Select` prefers native realtime providers (`dashscope`, `openai`, `gemini`) when configured and automatically falls back to local `cascade` on missing credentials or handshake failure. `TurnArbitrator` applies a 200 ms backchannel ducking guard and records barge-in telemetry without cancelling background work.
- **Worktree isolation and permission ceilings (`apps/orbd/infrastructure/gateway/worktree`, `apps/orbd/infrastructure/gateway/acp/adapter.go`, `packages/core/task/permission.go`):** New write project sessions run in isolated Git worktrees under `<repo>/.orb/worktrees/<slug>-<shortid>` on `orb/<slug>-<shortid>` and clean up via `ArchiveSession`. `PermissionCeiling` enforces monotonic grant caps and `TaskGrantTTL` scopes temporary approvals to task lifetime.
- **Surfaces, `orb-check`, and local MCP (`packages/core/surface`, `apps/orbd/infrastructure/surface`):** LiteXML v1 documents (`goal.xml`, `post.xml`), synchronous `orb-check` provenance/sandbox validation, and 3-layer on-demand prompt injection power `/surface/...` HTTP+WS routes, per-agent Bearer-token loopback `orb-surface` MCP endpoints, and the tool-less `PostComposer`.
- **Superagent-owned goals (`packages/core/goal`, `packages/core/agent/goals.go`, `apps/orbd/infrastructure/surface/goals.go`, [ADR 010](../decisions/010-superagent-owned-goals.md)):** the Main Agent sees `active_goals` (up to 8, with branches and recent requests) and has `open_goal`, `attach_goal` and `merge_goals`; with a goal book configured, `dispatch_agent` requires `goal_id` and a `branch` (`title`, optional `parent_id`, `depends_on`, `task_id`) and is refused until the run opened, attached or merged into that goal. Branches go `running` on submit, then `done`, `failed` or `cancelled`; task events keep them in step. orbd's `GoalBook` keeps them in `<data>/goals/<id>/.state/tasks.json` (served as the goal detail's `tasks`), keeps `sessions.json` in step, derives the summary status with `domain.GoalStatusOf`, and indexes each branch for `search_context`. Every human comment, answer and review request (`POST /surface/{goals|posts}/{id}/reviews`, or a comment with `"review": true`) becomes an unpinned superagent task carrying the goal's context; `@mentions` never route.
- **Orb-only FTS5 recall and memory consolidation (`packages/core/contextindex`, `apps/orbd/infrastructure/store/contextindex.go`, `packages/core/memory/consolidate.go`):** FTS5 (`unicode61` plus Go-generated overlapping CJK bigrams in `cjk`) indexes Orb's own turns, entries, tools, diffs, goals, posts, and comments, exposed via `recall_evidence` (voice) and `search_context`/`read_evidence` (Main Agent). Passive `MEMORY.md` injection is bounded (`injectionLimit = 2000`), and tool-less `Consolidator` (`Tools: nil`) compacts `MEMORY.md` while keeping `USER.md` untouched and supporting atomic `UndoStore` rollback.
- **Read-only Lookout patrol (`packages/core/proactive/lookout.go`, `apps/orbd/infrastructure/proactive/lookout.go`):** Wired into `apps/orbd/internal/runtime/engine.go`, `Lookout` + `DaemonLookoutSource` hold zero write, shell, or spawn handles and emit only quiet `PostIdea` suggestions backed by verified `EvidenceRef` pointers.
