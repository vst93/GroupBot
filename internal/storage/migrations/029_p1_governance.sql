-- P1 organizational projections. These records are separate from native
-- Agent history and are only available on explicitly opted-in native databases.
CREATE TABLE group_checkpoint_revisions (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  revision INTEGER NOT NULL CHECK(revision > 0),
  status TEXT NOT NULL CHECK(status IN ('candidate','current','rejected','archived')),
  objective TEXT NOT NULL,
  constraints_json TEXT NOT NULL,
  artifact_refs_json TEXT NOT NULL,
  open_questions_json TEXT NOT NULL,
  source_run_id TEXT REFERENCES runs(id),
  author_agent_id TEXT REFERENCES agents(id),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(group_id,revision)
);
CREATE INDEX group_checkpoint_current ON group_checkpoint_revisions(group_id,status,revision);
CREATE TABLE group_blackboard_entries (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK(revision > 0),
  status TEXT NOT NULL CHECK(status IN ('active','archived')),
  source_run_id TEXT REFERENCES runs(id),
  author_agent_id TEXT REFERENCES agents(id),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(group_id,key)
);
CREATE INDEX group_blackboard_active ON group_blackboard_entries(group_id,status,key);
CREATE TABLE memory_review_batches (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE memory_review_batch_items (
  batch_id TEXT NOT NULL REFERENCES memory_review_batches(id) ON DELETE CASCADE,
  memory_id TEXT NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
  expected_revision INTEGER NOT NULL,
  decision TEXT NOT NULL CHECK(decision IN ('activate','archive','promote')),
  from_revision INTEGER NOT NULL,
  to_revision INTEGER NOT NULL,
  content_hash TEXT NOT NULL,
  PRIMARY KEY(batch_id,memory_id)
);
