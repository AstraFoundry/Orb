-- The local reader has a single profile, independent of agent identities.
CREATE TABLE reader_profile (
    id INTEGER PRIMARY KEY CHECK(id=1),
    profile BLOB NOT NULL
);
CREATE TABLE stories (
    id TEXT PRIMARY KEY,
    subject TEXT NOT NULL UNIQUE,
    source TEXT NOT NULL,
    fingerprint TEXT NOT NULL,
    story BLOB NOT NULL,
    preview TEXT NOT NULL,
    feedback BLOB NOT NULL,
    comments INTEGER NOT NULL DEFAULT 0,
    participated INTEGER NOT NULL DEFAULT 0,
    hidden INTEGER NOT NULL DEFAULT 0,
    UNIQUE(source, fingerprint)
);
CREATE TABLE reader_commands (
    id TEXT PRIMARY KEY,
    fingerprint TEXT NOT NULL,
    response BLOB NOT NULL
);
CREATE TABLE research_checks (
    source TEXT PRIMARY KEY,
    fingerprint TEXT NOT NULL,
    checked INTEGER NOT NULL
);
