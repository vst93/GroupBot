CREATE TABLE workspace_roots (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 name TEXT NOT NULL,
 root_path TEXT NOT NULL,
 root_device TEXT NOT NULL,
 root_inode TEXT NOT NULL,
 created_at TEXT NOT NULL,
 UNIQUE(group_id,root_path)
);
CREATE TABLE tasks (
 id TEXT PRIMARY KEY,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 conversation_id TEXT NOT NULL REFERENCES conversations(id),
 title TEXT NOT NULL,
 work_type TEXT NOT NULL,
 target TEXT NOT NULL,
 target_version TEXT NOT NULL,
 lane TEXT NOT NULL CHECK(lane IN ('execute','review','experiment')),
 variant TEXT NOT NULL DEFAULT '',
 fingerprint TEXT NOT NULL,
 workspace_root_id TEXT REFERENCES workspace_roots(id),
 resource_path TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','claimed','completed','cancelled','needs_review')),
 claimed_by TEXT REFERENCES agents(id),
 claim_run_id TEXT REFERENCES runs(id),
 created_by_run_id TEXT REFERENCES runs(id),
 result_note TEXT NOT NULL DEFAULT '',
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(group_id,fingerprint)
);
CREATE INDEX tasks_group_status ON tasks(group_id,status,created_at,id);
CREATE TABLE resource_locks (
 resource_key TEXT PRIMARY KEY,
 task_id TEXT NOT NULL UNIQUE REFERENCES tasks(id),
 group_id TEXT NOT NULL REFERENCES groups(id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 claim_run_id TEXT NOT NULL REFERENCES runs(id),
 acquired_at TEXT NOT NULL
);
CREATE TABLE resource_writes (
 id TEXT PRIMARY KEY,
 task_id TEXT NOT NULL REFERENCES tasks(id),
 run_id TEXT NOT NULL REFERENCES runs(id),
 call_hash TEXT NOT NULL,
 resource_key TEXT NOT NULL,
 final_path TEXT NOT NULL,
 temp_path TEXT NOT NULL,
 content_hash TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('prepared','committed','failed','uncertain')),
 error_code TEXT,
 created_at TEXT NOT NULL,
 finished_at TEXT,
 UNIQUE(run_id,call_hash)
);
