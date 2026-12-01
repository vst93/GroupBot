-- Native collaboration tool calls are scoped to one execution. Store no raw prompt/tool data.
CREATE TABLE native_collaboration_audit (
 run_id TEXT NOT NULL REFERENCES runs(id),
 operation_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES native_groups(group_id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 operation TEXT NOT NULL,
 request_hash TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK(outcome IN ('succeeded','refused')),
 response_json TEXT NOT NULL,
 occurred_at TEXT NOT NULL,
 PRIMARY KEY(run_id,operation_id)
);
CREATE INDEX native_collaboration_audit_group ON native_collaboration_audit(group_id,occurred_at);
