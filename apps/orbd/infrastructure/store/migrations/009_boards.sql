-- Retain every committed revision. A head points to an immutable checkpoint.
CREATE TABLE board_heads (
    goal_id TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    revision INTEGER NOT NULL,
    deleted INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE board_revisions (
    goal_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    snapshot BLOB NOT NULL,
    PRIMARY KEY (goal_id, revision)
);
CREATE TABLE board_commands (
    goal_id TEXT NOT NULL,
    request_id TEXT NOT NULL,
    fingerprint BLOB NOT NULL,
    revision INTEGER NOT NULL,
    PRIMARY KEY (goal_id, request_id)
);
CREATE TABLE goal_receipts (
    goal_id TEXT NOT NULL,
    receipt TEXT NOT NULL,
    PRIMARY KEY (goal_id, receipt)
);
CREATE INDEX goal_by_receipt ON goal_receipts (receipt);
CREATE TABLE work_results (
    receipt TEXT PRIMARY KEY,
    owner TEXT NOT NULL,
    conversation TEXT NOT NULL,
    at INTEGER NOT NULL,
    result BLOB NOT NULL
);
CREATE TABLE surface_outbox (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL,
    target TEXT NOT NULL,
    revision INTEGER NOT NULL,
    UNIQUE (kind, target, revision)
);
