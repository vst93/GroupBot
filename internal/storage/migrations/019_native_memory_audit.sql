-- Native run-scoped memory reads are audited without copying prompts or results.
CREATE TABLE native_memory_tool_audit (
 run_id TEXT NOT NULL REFERENCES runs(id),
 operation_id TEXT NOT NULL,
 session_id TEXT NOT NULL REFERENCES sessions(id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 operation TEXT NOT NULL CHECK(operation IN ('memory_search','memory_read')),
 request_hash TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK(outcome IN ('succeeded','denied')),
 result_hash TEXT NOT NULL,
 occurred_at TEXT NOT NULL,
 PRIMARY KEY(run_id,operation_id)
);
CREATE INDEX native_memory_tool_audit_session ON native_memory_tool_audit(session_id,occurred_at);
