# Database

Orb persists state locally in a single SQLite database managed by `apps/desktop/infrastructure/store`.

## Engine and location

- **Driver:** `modernc.org/sqlite` (pure Go, no CGo SQLite dependency).
- **Path:** `<data>/orb.db`, where `<data>` is `~/Library/Application Support/Orb` by default or `ORB_DATA_DIR` when set (`infrastructure/datapath`).
- **Mode:** WAL (`journal_mode=WAL`) with up to 4 open/idle connections. Directory permissions are `0700`.

## Migrations

- Schema migrations are embedded SQL files in `apps/desktop/infrastructure/store/migrations/` (starting with `001_init.sql`) and applied automatically by `store.Open` (`migrate.go`).
- Never edit an already-shipped migration; add the next numbered file (`002_<name>.sql`).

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

## ID and timestamp strategy

- **IDs:** Opaque string identifiers (`SessionID`, `TurnID`, `FeedID`, `TriggerID`, `SkillID`, `FactID`), generated in Go (`github.com/google/uuid` or stable slugs for skills and borrowables).
- **Timestamps:** Stored as RFC 3339 text strings in UTC.
- **No secrets in SQLite:** API keys, OAuth tokens, and borrowed credentials are never stored in `orb.db`. They live in the macOS keychain (`infrastructure/keychain`).
