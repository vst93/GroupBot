-- Scheduled work is a time dimension on the existing scheduler, not a second
-- queue: a schedule materializes ordinary scheduler_jobs, so leases, fences,
-- idempotency keys, budget checks and native autonomy gates all still apply.
CREATE TABLE scheduled_tasks (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL,
-- A schedule targets either a Group or a single Agent. A Group schedule
-- dispatches into the Group's main conversation and leaves agent_id empty to
-- mean "the Group's leader, resolved at dispatch time" like reflections do.
-- An Agent schedule dispatches into that Agent's private conversation.
 scope TEXT NOT NULL CHECK(scope IN ('group','agent')),
 group_id TEXT REFERENCES groups(id) ON DELETE CASCADE,
 agent_id TEXT NOT NULL DEFAULT '',
 -- Optional attribution so native groups can satisfy the autonomy gate.
 goal_id TEXT NOT NULL DEFAULT '',
 task_id TEXT NOT NULL DEFAULT '',
 prompt TEXT NOT NULL,
 -- Fixed-interval scheduling in minutes. Bounds keep a typo from turning into
 -- a busy loop or a once-a-year job.
 interval_minutes INTEGER NOT NULL CHECK(interval_minutes BETWEEN 5 AND 43200),
 -- Disabled schedules keep their history and stop producing jobs.
 enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 -- The next instant this schedule may materialize a job.
 next_run_at TEXT NOT NULL,
 last_run_at TEXT NOT NULL DEFAULT '',
 -- Set when the Owner or an Agent created it, so audit can tell them apart.
 created_by TEXT NOT NULL DEFAULT 'owner',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 -- Exactly one target: a Group schedule names a Group, an Agent schedule names
 -- an Agent and no Group.
 CHECK((scope='group' AND group_id IS NOT NULL) OR (scope='agent' AND agent_id<>'' AND group_id IS NULL))
);
CREATE INDEX scheduled_tasks_due ON scheduled_tasks(enabled,next_run_at);
CREATE INDEX scheduled_tasks_owner ON scheduled_tasks(owner_id,group_id);
CREATE INDEX scheduled_tasks_agent ON scheduled_tasks(owner_id,agent_id);

-- Every materialization is recorded so a schedule cannot silently double-fire
-- and so the Owner can see what it actually produced.
CREATE TABLE scheduled_task_firings (
 scheduled_task_id TEXT NOT NULL REFERENCES scheduled_tasks(id) ON DELETE CASCADE,
 -- The scheduled instant, not the wall clock at claim time. Two workers racing
 -- on the same instant collapse into one row.
 fire_at TEXT NOT NULL,
 job_id TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 PRIMARY KEY(scheduled_task_id,fire_at)
);
