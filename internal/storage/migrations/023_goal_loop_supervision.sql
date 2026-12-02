CREATE TABLE goal_loop_controls (
 goal_id TEXT PRIMARY KEY REFERENCES goals(id) ON DELETE CASCADE,
 failure_limit INTEGER NOT NULL CHECK(failure_limit BETWEEN 1 AND 100),
 base_backoff_seconds INTEGER NOT NULL CHECK(base_backoff_seconds BETWEEN 1 AND 86400),
 max_backoff_seconds INTEGER NOT NULL CHECK(max_backoff_seconds BETWEEN base_backoff_seconds AND 604800),
 no_progress_seconds INTEGER NOT NULL DEFAULT 0 CHECK(no_progress_seconds BETWEEN 0 AND 2592000),
 failure_count INTEGER NOT NULL DEFAULT 0 CHECK(failure_count >= 0),
 next_dispatch_at TEXT,
 last_progress_at TEXT NOT NULL,
 pause_reason TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 updated_at TEXT NOT NULL
);
