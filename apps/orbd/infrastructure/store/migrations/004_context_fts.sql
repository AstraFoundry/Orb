-- Local Orb context for on-demand recall.
-- Rows are turns, entries, tools, diffs, goals, posts, and comments that Orb
-- itself stored. This index does not reference external agent logs.
CREATE TABLE context_records (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind IN ('turn', 'entry', 'tool', 'diff', 'goal', 'post', 'comment')),
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    files_json TEXT NOT NULL DEFAULT '[]',
    goal_id TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',
    post_id TEXT NOT NULL DEFAULT '',
    entry_start INTEGER NOT NULL DEFAULT 0,
    entry_end INTEGER NOT NULL DEFAULT 0,
    noise INTEGER NOT NULL DEFAULT 0 CHECK (noise IN (0, 1)),
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_context_records_kind ON context_records(kind);

CREATE INDEX idx_context_records_goal ON context_records(goal_id);

CREATE INDEX idx_context_records_session ON context_records(session_id);

CREATE INDEX idx_context_records_post ON context_records(post_id);

-- SQLite 3.54 ships an FTS5 trigram tokenizer, but one virtual table cannot
-- combine unicode61 with trigram, and trigram misses two-character CJK such
-- as "竞态". unicode61 indexes title, body, and files as words. The cjk
-- column stores overlapping bigrams produced in Go so mixed queries match.
CREATE VIRTUAL TABLE context_fts USING fts5(
    title,
    body,
    files,
    cjk,
    tokenize = 'unicode61'
);
