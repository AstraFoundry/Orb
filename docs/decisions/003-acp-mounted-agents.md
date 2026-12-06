# ADR 003: ACP as the only way to mount agents, one process per session

## Title

Mount local coding agents exclusively over the Agent Client Protocol (ACP) v1, spawning one isolated child process per session.

## Status

Accepted

## Context

Developers run multiple local coding agents (Cursor, Antigravity, Claude Code, Codex, OpenCode, Kimi, Qwen), each with different CLI flags, session stores, and auth flows. Orb needs a single uniform way to start sessions, stream thoughts/messages/tool calls/diffs/plans, forward permission requests, and cancel turns without writing bespoke PTY scrapers for each tool.

Live probing on this Mac confirmed that every working local agent speaks ACP v1 over stdio NDJSON, and exposed concrete hazards: Claude Code refuses nested launches when `CLAUDECODE` is inherited, Finder-launched apps have a minimal `PATH`, and sharing a single agent process across sessions couples crashes and auth state.

## Decision

1. **ACP v1 only.** `apps/desktop/infrastructure/acp` is the only package that speaks to coding agents, using ACP protocol version 1 over stdio NDJSON (`github.com/coder/acp-go-sdk`) from a fixed launch catalog.
2. **One process per session.** Every Orb session spawns its own child process in its own process group, with `CLAUDECODE`, `CLAUDE_CODE_*`, and `ELECTRON_RUN_AS_NODE` scrubbed and an augmented `PATH`.
3. **Orb owns session identity.** Orb persists its own `SessionID` and title alongside the agent's `RemoteID` (`acpSessionId`). Resume uses `session/load` (or `session/resume` where preferred) when advertised, rather than treating `session/list` as the sidebar source of truth.
4. **Permissions queue per session.** `session/request_permission` blocks one question at a time per session; timeout or barge-in defaults to `reject_once` (or `cancelled`).

## Consequences

- Uniform session timeline, diff rendering, plan display, and permission UI across all mounted agents.
- Crashes, auth failures, or cancellations in one session never disrupt other sessions.
- Clean transport boundary for Phase 2: replacing local stdio with a remote stream keeps the session registry and event mapping unchanged.
- Agents without working ACP support (such as deprecated Gemini CLI 0.57 on personal OAuth, replaced by `agy acp`) cannot be mounted until they speak ACP.

## Alternatives considered

- **PTY / CLI stdout scraping per agent:** Rejected. Brittle across agent upgrades, no structured tool calls or permission options.
- **Shared long-lived agent process for all sessions:** Rejected. Couples auth, working directories, and crashes; Antigravity and Claude Code explicitly push against shared processes.
- **Building Orb's own coding worker instead of mounting local agents:** Rejected. Violates Orb's product identity ("one voice for the agents you already use").

## References

- [`../research/acp-and-local-agents.md`](../research/acp-and-local-agents.md)
- [`../backend/infrastructure.md`](../backend/infrastructure.md)
