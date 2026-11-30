ALTER TABLE runs ADD COLUMN root_message_id TEXT REFERENCES messages(id);
ALTER TABLE runs ADD COLUMN parent_run_id TEXT REFERENCES runs(id);
ALTER TABLE runs ADD COLUMN handoff_depth INTEGER NOT NULL DEFAULT 0 CHECK(handoff_depth BETWEEN 0 AND 3);
CREATE INDEX runs_root ON runs(root_message_id,parent_run_id);
ALTER TABLE messages ADD COLUMN source_run_id TEXT REFERENCES runs(id);
CREATE TABLE tool_calls (
 run_id TEXT NOT NULL REFERENCES runs(id),
 call_id TEXT NOT NULL,
 name TEXT NOT NULL,
 argument_hash TEXT NOT NULL,
 result_json TEXT NOT NULL,
 PRIMARY KEY(run_id,call_id)
);
CREATE TABLE tool_audit (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 run_id TEXT NOT NULL REFERENCES runs(id),
 call_id TEXT NOT NULL,
 name TEXT NOT NULL,
 argument_hash TEXT NOT NULL,
 outcome TEXT NOT NULL,
 replayed INTEGER NOT NULL DEFAULT 0,
 occurred_at TEXT NOT NULL
);
CREATE INDEX tool_audit_run ON tool_audit(run_id,id);
CREATE TABLE handoffs (
 id TEXT PRIMARY KEY,
 root_message_id TEXT NOT NULL REFERENCES messages(id),
 source_run_id TEXT NOT NULL REFERENCES runs(id),
 source_agent_id TEXT NOT NULL REFERENCES agents(id),
 target_agent_id TEXT NOT NULL REFERENCES agents(id),
 idempotency_key TEXT NOT NULL,
 content_hash TEXT NOT NULL,
 message_id TEXT NOT NULL UNIQUE REFERENCES messages(id),
 target_run_id TEXT NOT NULL UNIQUE REFERENCES runs(id),
 UNIQUE(source_run_id,idempotency_key),
 UNIQUE(root_message_id,source_agent_id,target_agent_id)
);
