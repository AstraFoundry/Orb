-- Latest status per authorized source. No article text or instructions.
CREATE TABLE reader_runs (
    source TEXT PRIMARY KEY,
    revision INTEGER NOT NULL,
    checked INTEGER NOT NULL,
    outcome TEXT NOT NULL
);
