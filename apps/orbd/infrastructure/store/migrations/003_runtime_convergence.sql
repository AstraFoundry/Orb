ALTER TABLE settings ADD COLUMN realtime TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN realtime_model TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN brain_profile TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN visual TEXT NOT NULL DEFAULT '';
ALTER TABLE settings ADD COLUMN memory_library TEXT NOT NULL DEFAULT '';

CREATE TABLE runtime_tasks (
    id TEXT PRIMARY KEY,
    payload_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE gateway_sessions (
    id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    owner TEXT NOT NULL,
    role TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
