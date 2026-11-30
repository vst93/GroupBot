CREATE TABLE artifacts (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 goal_id TEXT REFERENCES goals(id) ON DELETE CASCADE,
 task_id TEXT REFERENCES tasks(id) ON DELETE CASCADE,
 source_run_id TEXT NOT NULL REFERENCES runs(id),
 kind TEXT NOT NULL,
 title TEXT NOT NULL,
 summary TEXT NOT NULL,
 uri TEXT NOT NULL DEFAULT '',
 version TEXT NOT NULL DEFAULT '',
 content_hash TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'submitted' CHECK(status IN ('submitted','approved','rejected')),
 reviewed_by TEXT NOT NULL DEFAULT '',
 review_note TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX artifacts_goal_status ON artifacts(goal_id,status,created_at,id);
CREATE INDEX artifacts_task_status ON artifacts(task_id,status,created_at,id);

CREATE TABLE approval_requests (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 source_run_id TEXT NOT NULL REFERENCES runs(id),
 action TEXT NOT NULL,
 rationale TEXT NOT NULL,
 arguments_json TEXT NOT NULL,
 arguments_hash TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','approved','rejected','expired')),
 reviewed_by TEXT NOT NULL DEFAULT '',
 review_note TEXT NOT NULL DEFAULT '',
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(source_run_id,arguments_hash)
);
CREATE INDEX approval_requests_pending ON approval_requests(owner_id,status,created_at,id);
