CREATE TABLE agents (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  name TEXT NOT NULL,
  instructions TEXT NOT NULL DEFAULT '',
  runtime TEXT NOT NULL CHECK(runtime IN ('mock')),
  archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
  created_at TEXT NOT NULL
);
CREATE INDEX agents_owner ON agents(owner_id, archived);
CREATE TABLE conversations (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  agent_id TEXT NOT NULL REFERENCES agents(id),
  title TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX conversations_owner ON conversations(owner_id, created_at);
CREATE TABLE sessions (
  id TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL UNIQUE REFERENCES conversations(id),
  agent_id TEXT NOT NULL REFERENCES agents(id),
  generation INTEGER NOT NULL DEFAULT 1,
  committed_seq INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE messages (
  id TEXT PRIMARY KEY,
  conversation_id TEXT NOT NULL REFERENCES conversations(id),
  seq INTEGER NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('user','assistant')),
  content TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(conversation_id, seq)
);
CREATE TABLE runs (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL REFERENCES sessions(id),
  conversation_id TEXT NOT NULL REFERENCES conversations(id),
  message_id TEXT NOT NULL UNIQUE REFERENCES messages(id),
  idempotency_key TEXT NOT NULL,
  runtime TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('queued','running','completed','failed','cancelled','interrupted')),
  input_seq INTEGER NOT NULL,
  context_upper_seq INTEGER NOT NULL DEFAULT 0,
  error_code TEXT,
  created_at TEXT NOT NULL,
  finished_at TEXT,
  UNIQUE(conversation_id, idempotency_key)
);
CREATE INDEX runs_queue ON runs(status, created_at);
CREATE UNIQUE INDEX one_active_run_per_session ON runs(session_id) WHERE status = 'running';
CREATE TABLE events (
  cursor INTEGER PRIMARY KEY AUTOINCREMENT,
  conversation_id TEXT NOT NULL REFERENCES conversations(id),
  type TEXT NOT NULL,
  data TEXT NOT NULL,
  occurred_at TEXT NOT NULL
);
CREATE INDEX events_conversation ON events(conversation_id, cursor);
CREATE TABLE context_batches (
  run_id TEXT PRIMARY KEY REFERENCES runs(id),
  session_id TEXT NOT NULL REFERENCES sessions(id),
  generation INTEGER NOT NULL,
  through_seq INTEGER NOT NULL,
  input_bytes INTEGER NOT NULL,
  omitted_messages INTEGER NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('prepared','committed'))
);
CREATE TABLE usage_records (
  run_id TEXT PRIMARY KEY REFERENCES runs(id),
  source TEXT NOT NULL,
  input_bytes INTEGER NOT NULL,
  output_bytes INTEGER NOT NULL,
  input_tokens INTEGER,
  output_tokens INTEGER,
  cost_usd REAL
);
