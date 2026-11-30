-- Preserve every existing Agent while expanding the runtime constraint.
-- Deferred FK checking keeps conversation/session references valid at commit.
PRAGMA defer_foreign_keys=ON;
CREATE TABLE agents_migration_backup AS SELECT * FROM agents;
DROP TABLE agents;
CREATE TABLE agents (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  name TEXT NOT NULL,
  instructions TEXT NOT NULL DEFAULT '',
  runtime TEXT NOT NULL CHECK(runtime IN ('mock','pi')),
  archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
  created_at TEXT NOT NULL,
  model_id TEXT NOT NULL DEFAULT '',
  CHECK((runtime='mock' AND model_id='') OR (runtime='pi' AND model_id<>''))
);
INSERT INTO agents(id,owner_id,name,instructions,runtime,archived,created_at)
SELECT id,owner_id,name,instructions,runtime,archived,created_at FROM agents_migration_backup;
DROP TABLE agents_migration_backup;
CREATE INDEX agents_owner ON agents(owner_id, archived);
ALTER TABLE runs ADD COLUMN model_id TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN last_run_id TEXT NOT NULL DEFAULT '';
ALTER TABLE context_batches ADD COLUMN runtime_receipt TEXT;
ALTER TABLE usage_records ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_records ADD COLUMN model TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_records ADD COLUMN api TEXT NOT NULL DEFAULT '';
ALTER TABLE usage_records ADD COLUMN network_attempts INTEGER;
ALTER TABLE usage_records ADD COLUMN cached_input_tokens INTEGER;
ALTER TABLE usage_records ADD COLUMN cache_write_tokens INTEGER;
