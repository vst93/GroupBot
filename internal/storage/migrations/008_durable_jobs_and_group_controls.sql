ALTER TABLE groups ADD COLUMN execution_state TEXT NOT NULL DEFAULT 'running' CHECK(execution_state IN ('running','paused','stopped'));
ALTER TABLE groups ADD COLUMN control_revision INTEGER NOT NULL DEFAULT 1 CHECK(control_revision > 0);
ALTER TABLE groups ADD COLUMN stop_reason TEXT NOT NULL DEFAULT '';

CREATE TABLE scheduler_jobs (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 goal_id TEXT REFERENCES goals(id) ON DELETE CASCADE,
 task_id TEXT REFERENCES tasks(id) ON DELETE CASCADE,
 agent_id TEXT NOT NULL REFERENCES agents(id),
 event_key TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','leased','waiting','completed','failed','cancelled','interrupted')),
 attempt INTEGER NOT NULL DEFAULT 0 CHECK(attempt >= 0),
 fence INTEGER NOT NULL DEFAULT 0 CHECK(fence >= 0),
 lease_owner TEXT NOT NULL DEFAULT '',
 lease_until TEXT,
 heartbeat_at TEXT,
 payload TEXT NOT NULL DEFAULT '{}',
 result TEXT NOT NULL DEFAULT '',
 error_code TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(group_id,event_key),
 CHECK(goal_id IS NOT NULL OR task_id IS NOT NULL)
);
CREATE INDEX scheduler_jobs_ready ON scheduler_jobs(status,created_at,id);
CREATE INDEX scheduler_jobs_lease ON scheduler_jobs(status,lease_until) WHERE status='leased';
ALTER TABLE scheduler_jobs ADD COLUMN run_id TEXT REFERENCES runs(id);
