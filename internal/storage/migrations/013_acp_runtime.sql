-- Extend the legacy Agent runtime enum with the opt-in ACP bridge.
-- Native development databases skip this line and use 030_acp_runtime.sql,
-- because 014_native_chat owns the native Agent constraint.
PRAGMA defer_foreign_keys=ON;

CREATE TABLE agents_acp_backup AS SELECT * FROM agents;
DROP TABLE agents;
CREATE TABLE agents (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL,
 instructions TEXT NOT NULL DEFAULT '',
 runtime TEXT NOT NULL CHECK(runtime IN ('mock','pi','codex','acp')),
 archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
 created_at TEXT NOT NULL,
 model_id TEXT NOT NULL DEFAULT '',
 CHECK((runtime='mock' AND model_id='') OR (runtime IN ('pi','codex','acp') AND model_id<>''))
);
INSERT INTO agents SELECT * FROM agents_acp_backup;
DROP TABLE agents_acp_backup;
CREATE INDEX agents_owner ON agents(owner_id,archived);
