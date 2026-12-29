CREATE TABLE IF NOT EXISTS runs (
    id             TEXT PRIMARY KEY,
    started_at     TEXT NOT NULL,
    mode           TEXT NOT NULL CHECK (mode IN ('?', '!', '&')),
    command        TEXT NOT NULL,
    cwd            TEXT NOT NULL,
    shell          TEXT NOT NULL,
    state          TEXT NOT NULL CHECK (state IN ('running', 'finished', 'not_started', 'unknown')),
    exit_code      INTEGER CHECK (exit_code BETWEEN 0 AND 255),
    stop_requested INTEGER NOT NULL DEFAULT 0 CHECK (stop_requested IN (0, 1)),
    source_issue   TEXT CHECK (source_issue IN ('reference_failed', 'source_incomplete')),
    output_issue   TEXT CHECK (output_issue IN ('output_limit', 'history_full', 'storage_error')),
    size_bytes     INTEGER NOT NULL CHECK (size_bytes >= 0),
    CHECK ((state = 'finished') = (exit_code IS NOT NULL)),
    CHECK (stop_requested = 0 OR mode = '&')
) STRICT;

CREATE INDEX IF NOT EXISTS running_runs ON runs(state) WHERE state = 'running';

CREATE TABLE IF NOT EXISTS chunks (
    run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
    seq    INTEGER NOT NULL CHECK (seq >= 0),
    stream INTEGER NOT NULL CHECK (stream IN (1, 2)),
    data   BLOB NOT NULL,
    PRIMARY KEY (run_id, seq)
) STRICT, WITHOUT ROWID;

CREATE TABLE IF NOT EXISTS usage (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    used_bytes INTEGER NOT NULL CHECK (used_bytes >= 0)
) STRICT;
