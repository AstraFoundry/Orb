# Database

The daemon manages `orb.db` through [its SQLite store](../../apps/orbd/infrastructure/store/). Surface documents, assets, memory libraries and credentials have separate storage boundaries.

## Engine and location

**Which data belongs in the database?** · [Storage · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart LR
    R["Runtime"] -->|Task and session records| D[(orb.db)]
    B["Goal boards"] -->|Revisions and receipts| D
    F["Editorial reader"] -->|Profiles and stories| D
    S["Surface store"] -->|Documents and assets| X[(surfaces/)]
    M["Memory library"] -->|USER.md and MEMORY.md| Y[(memory/)]
    K["Credential adapter"] -->|Secrets| Z[(macOS Keychain)]
```

Task and board records share SQLite. Documents, memory and credentials have separate owners and recovery paths.

[`store/migrate.go`](../../apps/orbd/infrastructure/store/migrate.go) · [`memory/markdown.go`](../../apps/orbd/infrastructure/memory/markdown.go) · [`openEngine`](../../apps/orbd/internal/runtime/engine.go#L130)

The diagram groups writes by owner. See [the directory layout](../project/architecture.md#data-directory-layout) for file locations.

- **Driver:** `modernc.org/sqlite` (pure Go, no CGo SQLite dependency).
- **Path:** `<data>/orb.db`, where `<data>` is `~/Library/Application Support/Orb` by default or `ORB_DATA_DIR` when set (`infrastructure/datapath`).
- **Mode:** WAL (`journal_mode=WAL`) with up to 4 open/idle connections. Directory permissions are `0700`.

## Migrations

- Schema migrations are embedded SQL files in `apps/orbd/infrastructure/store/migrations/` (starting with `001_init.sql`) and applied automatically by `store.Open` (`migrate.go`).
- Never edit an already-shipped migration; add the next numbered file.

## Tables (`001_init.sql`)

| Table | Primary key | Notes |
| --- | --- | --- |
| `settings` | `id` (`CHECK (id = 1)`) | Singleton row for `application.Settings` |
| `meta` | `key` | Key/value metadata (such as `onboarded`) |
| `sessions` | `id` | `domain.Session`; nested `Pending` and `Plan` stored as JSON (`pending_json`, `plan_json`). `activity` was added in `002_session_activity.sql`. |
| `entries` | `(session_id, seq)` | `domain.Entry` timeline; `Tool`, `Plan`, `Permission` stored as JSON |
| `turns` | `id` | `domain.Turn` conversation history; indexed by `at` (`idx_turns_at`) |
| `feed_items` | `id` | `domain.FeedItem`; indexed by `created_at` (`idx_feed_created`) |
| `triggers` | `id` | `domain.Trigger` schedules and watches |
| `skills` | `id` | `domain.Skill`; `Commands` stored as JSON |
| `facts` | `id` | `domain.Fact` remembered facts |
| `agent_prefs` | `agent_id` | Per-agent `enabled` toggle |

## Branch session journal

`apps/orbd/infrastructure/store/migrations/006_branch_journal.sql` adds the tables for gateway sessions Orb dispatched ([ADR 018](../decisions/018-live-timelines-for-branch-sessions.md)):

| Table | Primary key | Notes |
| --- | --- | --- |
| `branch_sessions` | `id` | Projected `domain.Session` for a branch. `Pending` and `Plan` are JSON. |
| `branch_entries` | `(session_id, seq)` | Projected timeline. `Tool` and `Permission` are JSON. The newest 400 rows are kept. |

These are not the Phase 1 `sessions` and `entries` tables. Loading those resets every non-closed session to idle.

## ID and timestamp strategy

- **IDs:** Opaque string identifiers (`SessionID`, `TurnID`, `FeedID`, `TriggerID`, `SkillID`, `FactID`), generated in Go (`github.com/google/uuid` or stable slugs for skills and borrowables).
- **Timestamps:** Stored as RFC 3339 text strings in UTC.
- **No secrets in SQLite:** API keys, OAuth tokens, and borrowed credentials are never stored in `orb.db`. They live in the macOS keychain (`infrastructure/keychain`).

## Board journal

[Migration 009](../../apps/orbd/infrastructure/store/migrations/009_boards.sql) defines the board journal. Arrows below show logical lookup keys. Receipt bindings and terminal results can arrive independently, so the relation is resolved by receipt ID when reading.

**Which keys identify a board revision and its results?** · [Schema · `61b87c8`](../README.md#reading-and-refreshing-diagrams)

```mermaid
flowchart LR
    H[(board_heads)] -->|goal_id and revision| B[(board_revisions)]
    C[(board_commands)] -->|goal_id and revision| B
    H -->|goal_id| G[(goal_receipts)]
    G -->|receipt| R[(work_results)]
```

A head selects one immutable revision. A goal can have multiple receipts, and each receipt identifies at most one stored result.

[`migrations/009_boards.sql`](../../apps/orbd/infrastructure/store/migrations/009_boards.sql) · [`GoalsForReceipt`](../../apps/orbd/infrastructure/store/boards.go#L210)

The head stores the owner. A command is identified by goal and request ID. The stored fingerprint detects reuse with a different payload. Surface files and SQLite have separate commit points. [ADR 033](../decisions/033-goal-boards-and-editorial-reader.md) describes recovery and the independent [reader schema](../../apps/orbd/infrastructure/store/migrations/010_editorial.sql).

## Reader preferences

[ADR 034](../decisions/034-feed-preferences.md) stores instruction Markdown and up to three earlier versions in the existing reader profile JSON. A profile revision guards writes. Legacy feedback with no vote timestamp cannot bias other stories. [Migration 011](../../apps/orbd/infrastructure/store/migrations/011_reader_runs.sql) keeps one row per source with revision, check time in Unix milliseconds and outcome. The existing successful check clock stays in Unix seconds. A failed attempt cannot advance it. Revocation removes both records. Reset also clears command retries and advances feedback revisions to reject stale votes.
