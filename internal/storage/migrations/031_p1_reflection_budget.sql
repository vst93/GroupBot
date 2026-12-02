-- P1 reflection is an explicit, budgeted queue. It is disabled until an Owner
-- configures a Group control; inserting a candidate never wakes a model.
CREATE TABLE reflection_controls (
 group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 daily_run_limit INTEGER NOT NULL CHECK(daily_run_limit BETWEEN 1 AND 1000),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 updated_at TEXT NOT NULL
);

CREATE TABLE reflection_requests (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 goal_id TEXT REFERENCES goals(id) ON DELETE SET NULL,
 source_run_id TEXT REFERENCES runs(id) ON DELETE SET NULL,
 trigger TEXT NOT NULL CHECK(trigger IN ('task.completed','task.failed','goal.completed','goal.paused','owner.requested')),
 dedupe_key TEXT NOT NULL UNIQUE,
 status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','leased','completed','rejected','cancelled')),
 attempt INTEGER NOT NULL DEFAULT 0 CHECK(attempt >= 0),
 lease_owner TEXT NOT NULL DEFAULT '',
 lease_until TEXT NOT NULL DEFAULT '',
 result TEXT NOT NULL DEFAULT '',
 error_code TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX reflection_queue ON reflection_requests(group_id,status,created_at);

CREATE TABLE strategy_proposals (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 reflection_id TEXT NOT NULL REFERENCES reflection_requests(id) ON DELETE RESTRICT,
 title TEXT NOT NULL,
 proposal TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'candidate' CHECK(status IN ('candidate','approved','rejected','archived')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 reviewed_at TEXT,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX strategy_proposals_group ON strategy_proposals(group_id,status,created_at);
