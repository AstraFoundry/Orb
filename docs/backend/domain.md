# Domain layer

`packages/core/domain` holds Orb's business vocabulary. It imports only the Go standard library (`encoding/json`, `time`) and has no knowledge of SQLite, HTTP, ACP JSON-RPC, audio devices, or MyGo.

## Files and aggregates

| File | Core types | Responsibility |
| --- | --- | --- |
| `agent.go` | `AgentID`, `Agent`, `AgentAvailability` | Local ACP-capable coding agents, availability (`unknown`, `probing`, `ready`, `needs-auth`, `missing`, `broken`), capabilities, modes, and models |
| `session.go` | `SessionID`, `Session`, `SessionStatus`, `PlanStep`, `PermissionRequest`, `PermissionOption`, `Entry`, `EntryKind`, `ToolCall`, `ToolStatus`, `FileDiff` | Sessions Orb drives on mounted agents, timeline entries, diffs, plans, and pending permission requests |
| `conversation.go` | `TurnID`, `Turn`, `Speaker`, `TurnAction`, `ActionKind`, `Voice`, `VoicePhase` | Orb's own conversation turns, spoken byte offset (`Spoken`), interruption flag, action chips, and duplex voice phases (`off`, `starting`, `listening`, `hearing`, `thinking`, `speaking`) |
| `proactive.go` | `FeedID`, `FeedItem`, `FeedKind`, `FeedAction`, `TriggerID`, `Trigger`, `TriggerKind`, `SkillID`, `Skill`, `SkillKind`, `SkillStatus`, `SkillCommand`, `FactID`, `Fact` | Operational feed items, automations/triggers, learned, borrowed, or document skills (`SKILL.md` procedures, [ADR 020](../decisions/020-self-evolving-harness-skill.md)), and remembered facts |
| `borrow.go` | `Borrowable`, `BorrowKind` | Scanned configuration (`mcp`, `skill`, `rule`) from other agents with conflict detection and redacted summaries |
| `connector.go` | `ConnectorID`, `Connector`, `Icon` | MCP servers Orb can use. A connector has no origin: once it is Orb's, it is Orb's own. `Icon.Src` in State is a checked `data:` URI |
| `page.go` | `Page`, `PageTool`, `PageToolRisk`, `PageToolCall`, `PageToolResult` | The open window: path, title, compact context, tools the window runs (`read`, `write`, `destructive`), and a version that makes a stale call fail |
| `brain.go` | `BrainSource`, `VoiceOption` | A language model Orb can think with (`orb:<provider>` or `arion:<provider>`) and a voice it can speak in. `Models` is the provider's chat list. Secrets are never part of either |

## Domain rules

See [goal ownership](#goal-ownership) for the distinction between task and session identities.

- **Stable Orb IDs:** `Session.ID` (`SessionID`) is owned by Orb and survives restarts; `Session.RemoteID` holds the agent's ACP `sessionId`.
- **Plain user-facing problems:** `Agent.Problem`, `Session.Problem`, `Voice.Problem`, and `Skill.Problem` hold short, plain sentences for display. Never store raw stack traces or JSON-RPC error codes in `Problem`.
- **Spoken prefix tracking:** `Turn.Spoken` records how many bytes of `Turn.Text` were actually spoken aloud. When a barge-in happens, `Turn.Interrupted` is set and `Turn.Spoken` freezes at the heard prefix.
- **Additive evolution:** `packages/core/domain` is owned by the lead; backend packages extend types only additively.

## Goal ownership

A request can carry a runtime task ID. A branch attempt gets its own agent session, even when several attempts use the same agent.

**How do requests and agent sessions relate to a goal?** · [Domain · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart TD
    P["Project"] -.->|Optional filing| G["Goal"]
    G -->|History| R["GoalRequest"]
    R -->|Optional task ID| T["Runtime task"]
    T -->|Terminal receipt| O["Work result"]
    G -->|Plan| B["GoalTask"]
    B -->|Branch attempt| S["Orb session ID"]
    S -->|remote ID| N["Backend session binding"]
    S -->|entry sequence| E["Timeline entries"]
    V["EvidenceRef"] -.->|session and range| E
    G -->|Standing automation| A["Trigger IDs"]
```

Requests capture user intent. Branches record execution, and evidence can point into a specific session timeline.

[`domain/goal.go`](../../packages/core/domain/goal.go) · [`domain/session.go`](../../packages/core/domain/session.go)

These edges describe domain relationships. The [journal diagram](database.md#board-journal) shows how the store resolves a receipt to a board.
