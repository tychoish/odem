-- Persistent event-sourced secretary schema (separate from read-only minutes.db).

CREATE TABLE IF NOT EXISTS singings (
    id TEXT PRIMARY KEY,
    title TEXT NOT NULL,
    location TEXT NOT NULL DEFAULT '',
    classification TEXT NOT NULL,
    start_date TEXT NOT NULL,
    end_date TEXT NOT NULL DEFAULT '',
    calendar_rule_id TEXT NOT NULL DEFAULT '',
    default_book TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    finalized_at TEXT
);

CREATE TABLE IF NOT EXISTS singing_events (
    id TEXT PRIMARY KEY,
    singing_id TEXT NOT NULL REFERENCES singings(id),
    sequence_number INTEGER NOT NULL,
    type TEXT NOT NULL,
    payload TEXT NOT NULL,
    amends_sequence INTEGER,
    actor TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    UNIQUE(singing_id, sequence_number)
);

CREATE INDEX IF NOT EXISTS idx_singing_stream
    ON singing_events(singing_id, sequence_number);

CREATE INDEX IF NOT EXISTS idx_singing_amends
    ON singing_events(singing_id, amends_sequence)
    WHERE amends_sequence IS NOT NULL;
