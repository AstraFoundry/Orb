CREATE TABLE settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    language TEXT NOT NULL,
    proactivity TEXT NOT NULL,
    approval TEXT NOT NULL,
    workspace TEXT NOT NULL,
    brain TEXT NOT NULL,
    brain_model TEXT NOT NULL,
    brain_base_url TEXT NOT NULL,
    voice TEXT NOT NULL,
    hold_to_talk TEXT NOT NULL,
    quiet_from TEXT NOT NULL,
    quiet_until TEXT NOT NULL
);

CREATE TABLE meta (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE sessions (
    id TEXT PRIMARY KEY,
    agent_id TEXT NOT NULL,
    remote_id TEXT NOT NULL,
    title TEXT NOT NULL,
    cwd TEXT NOT NULL,
    status TEXT NOT NULL,
    problem TEXT NOT NULL,
    summary TEXT NOT NULL,
    stop_reason TEXT NOT NULL,
    pending_json TEXT NOT NULL,
    plan_json TEXT NOT NULL,
    unread INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE entries (
    session_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    at TEXT NOT NULL,
    kind TEXT NOT NULL,
    text TEXT NOT NULL,
    tool_json TEXT NOT NULL,
    plan_json TEXT NOT NULL,
    permission_json TEXT NOT NULL,
    answer TEXT NOT NULL,
    by TEXT NOT NULL,
    PRIMARY KEY (session_id, seq)
);

CREATE TABLE turns (
    id TEXT PRIMARY KEY,
    speaker TEXT NOT NULL,
    text TEXT NOT NULL,
    spoken INTEGER NOT NULL,
    done INTEGER NOT NULL,
    interrupted INTEGER NOT NULL,
    typed INTEGER NOT NULL,
    actions_json TEXT NOT NULL,
    at TEXT NOT NULL
);

CREATE INDEX idx_turns_at ON turns(at);

CREATE TABLE feed_items (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    source TEXT NOT NULL,
    session_id TEXT NOT NULL,
    trigger_id TEXT NOT NULL,
    skill_id TEXT NOT NULL,
    actions_json TEXT NOT NULL,
    spoken INTEGER NOT NULL,
    urgent INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    resolved_at TEXT NOT NULL
);

CREATE INDEX idx_feed_created ON feed_items(created_at);

CREATE TABLE triggers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    spec TEXT NOT NULL,
    instruction TEXT NOT NULL,
    by_orb INTEGER NOT NULL,
    enabled INTEGER NOT NULL,
    last_fired TEXT NOT NULL,
    next_fire TEXT NOT NULL,
    last_outcome TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE skills (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    description TEXT NOT NULL,
    target TEXT NOT NULL,
    commands_json TEXT NOT NULL,
    origin TEXT NOT NULL,
    status TEXT NOT NULL,
    problem TEXT NOT NULL,
    path TEXT NOT NULL,
    used_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE facts (
    id TEXT PRIMARY KEY,
    text TEXT NOT NULL,
    source TEXT NOT NULL,
    at TEXT NOT NULL
);

CREATE TABLE agent_prefs (
    agent_id TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL
);
