-- Native Agents could only read memory, so "remember that ..." ended in a tool
-- refusal with no answer. Allow memory_propose in the same run-scoped ledger.
-- SQLite cannot widen a CHECK constraint in place, so rebuild the audit table;
-- rows and the session index are preserved.
CREATE TABLE native_memory_tool_audit_next (
 run_id TEXT NOT NULL REFERENCES runs(id),
 operation_id TEXT NOT NULL,
 session_id TEXT NOT NULL REFERENCES sessions(id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 operation TEXT NOT NULL CHECK(operation IN ('memory_search','memory_read','memory_propose')),
 request_hash TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK(outcome IN ('succeeded','denied')),
 result_hash TEXT NOT NULL,
 occurred_at TEXT NOT NULL,
 PRIMARY KEY(run_id,operation_id)
);

INSERT INTO native_memory_tool_audit_next(run_id,operation_id,session_id,agent_id,operation,request_hash,outcome,result_hash,occurred_at)
 SELECT run_id,operation_id,session_id,agent_id,operation,request_hash,outcome,result_hash,occurred_at FROM native_memory_tool_audit;

DROP TABLE native_memory_tool_audit;

ALTER TABLE native_memory_tool_audit_next RENAME TO native_memory_tool_audit;

CREATE INDEX native_memory_tool_audit_session ON native_memory_tool_audit(session_id,occurred_at);
