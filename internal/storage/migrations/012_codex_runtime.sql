-- Preserve Agent rows and all referencing conversations while extending runtime values.
PRAGMA defer_foreign_keys=ON;
CREATE TABLE agents_codex_backup AS SELECT * FROM agents;
DROP TABLE agents;
CREATE TABLE agents (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  name TEXT NOT NULL,
  instructions TEXT NOT NULL DEFAULT '',
  runtime TEXT NOT NULL CHECK(runtime IN ('mock','pi','codex')),
  archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
  created_at TEXT NOT NULL,
  model_id TEXT NOT NULL DEFAULT '',
  CHECK((runtime='mock' AND model_id='') OR (runtime IN ('pi','codex') AND model_id<>''))
);
INSERT INTO agents(id,owner_id,name,instructions,runtime,archived,created_at,model_id)
SELECT id,owner_id,name,instructions,runtime,archived,created_at,model_id FROM agents_codex_backup;
DROP TABLE agents_codex_backup;
CREATE INDEX agents_owner ON agents(owner_id, archived);
