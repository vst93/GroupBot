-- Native development migration: add the opt-in ACP bridge alongside pi-native.
PRAGMA defer_foreign_keys=ON;

CREATE TABLE agents_acp_native_backup AS SELECT * FROM agents;
DROP TABLE agents;
CREATE TABLE agents (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL,
 instructions TEXT NOT NULL DEFAULT '',
 runtime TEXT NOT NULL CHECK(runtime IN ('mock','pi','codex','acp','pi-native')),
 archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
 created_at TEXT NOT NULL,
 model_id TEXT NOT NULL DEFAULT '',
 CHECK((runtime IN ('mock','pi-native') AND model_id='') OR (runtime IN ('pi','codex','acp') AND model_id<>''))
);
INSERT INTO agents SELECT * FROM agents_acp_native_backup;
DROP TABLE agents_acp_native_backup;
CREATE INDEX agents_owner ON agents(owner_id,archived);
