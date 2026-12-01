-- Native-development mode only. Historical runs receive no fabricated claim.
-- Pre-upgrade busy/unknown references remain unreconciled; Recover handles runs.
ALTER TABLE native_sessions ADD COLUMN execution_fence INTEGER NOT NULL DEFAULT 0 CHECK(execution_fence >= 0);
CREATE TABLE native_execution_claims (
 run_id TEXT PRIMARY KEY REFERENCES runs(id),
 session_id TEXT NOT NULL REFERENCES native_sessions(session_id),
 fence INTEGER NOT NULL CHECK(fence > 0),
 state TEXT NOT NULL CHECK(state IN ('open','closed','abandoned')),
 created_at TEXT NOT NULL,
 finished_at TEXT,
 UNIQUE(session_id,fence)
);
CREATE UNIQUE INDEX native_one_open_execution ON native_execution_claims(session_id) WHERE state='open';
