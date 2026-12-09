-- Branch session journals. These are not the Phase 1 sessions and entries
-- tables: App.load resets every non-closed row there to idle, which would
-- drop a live plan, an open permission, and the working or waiting status.

CREATE TABLE branch_sessions (
    id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    title TEXT NOT NULL,
    status TEXT NOT NULL,
    problem TEXT NOT NULL,
    activity TEXT NOT NULL,
    stop_reason TEXT NOT NULL,
    pending_json TEXT NOT NULL,
    plan_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE branch_entries (
    session_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    at TEXT NOT NULL,
    kind TEXT NOT NULL,
    text TEXT NOT NULL,
    tool_json TEXT NOT NULL,
    permission_json TEXT NOT NULL,
    answer TEXT NOT NULL,
    by TEXT NOT NULL,
    PRIMARY KEY (session_id, seq)
);
