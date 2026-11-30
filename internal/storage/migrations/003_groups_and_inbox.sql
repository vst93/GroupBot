PRAGMA defer_foreign_keys=ON;
CREATE TABLE groups (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL,
 leader_id TEXT REFERENCES agents(id),
 main_conversation_id TEXT NOT NULL UNIQUE REFERENCES conversations(id) DEFERRABLE INITIALLY DEFERRED,
 created_at TEXT NOT NULL
);
CREATE INDEX groups_owner ON groups(owner_id,created_at);
CREATE TABLE memberships (
 ordinal INTEGER PRIMARY KEY AUTOINCREMENT,
 group_id TEXT NOT NULL REFERENCES groups(id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 UNIQUE(group_id,agent_id)
);

CREATE TABLE conversations_backup AS SELECT * FROM conversations;
CREATE TABLE sessions_backup AS SELECT * FROM sessions;
CREATE TABLE runs_backup AS SELECT r.*,s.agent_id FROM runs r JOIN sessions s ON s.id=r.session_id;
DROP TABLE runs;
DROP TABLE sessions;
DROP TABLE conversations;
CREATE TABLE conversations (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 agent_id TEXT REFERENCES agents(id),
 title TEXT NOT NULL,
 created_at TEXT NOT NULL,
 group_id TEXT REFERENCES groups(id),
 parent_id TEXT REFERENCES conversations(id),
 CHECK((agent_id IS NOT NULL AND group_id IS NULL AND parent_id IS NULL) OR (agent_id IS NULL AND group_id IS NOT NULL))
);
INSERT INTO conversations(id,owner_id,agent_id,title,created_at) SELECT * FROM conversations_backup;
CREATE INDEX conversations_owner ON conversations(owner_id,created_at);
CREATE INDEX conversations_group ON conversations(group_id);
CREATE TABLE sessions (
 id TEXT PRIMARY KEY,
 conversation_id TEXT NOT NULL REFERENCES conversations(id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 generation INTEGER NOT NULL DEFAULT 1,
 committed_seq INTEGER NOT NULL DEFAULT 0,
 last_run_id TEXT NOT NULL DEFAULT '',
 UNIQUE(conversation_id,agent_id)
);
INSERT INTO sessions SELECT * FROM sessions_backup;
CREATE TABLE runs (
 id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL REFERENCES sessions(id),
 conversation_id TEXT NOT NULL REFERENCES conversations(id),
 message_id TEXT NOT NULL REFERENCES messages(id),
 idempotency_key TEXT NOT NULL,
 runtime TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('queued','running','completed','failed','cancelled','interrupted')),
 input_seq INTEGER NOT NULL,
 context_upper_seq INTEGER NOT NULL DEFAULT 0,
 error_code TEXT,
 created_at TEXT NOT NULL,
 finished_at TEXT,
 model_id TEXT NOT NULL DEFAULT '',
 agent_id TEXT NOT NULL REFERENCES agents(id),
 group_id TEXT REFERENCES groups(id),
 UNIQUE(session_id,message_id),
 UNIQUE(session_id,idempotency_key)
);
INSERT INTO runs(id,session_id,conversation_id,message_id,idempotency_key,runtime,status,input_seq,context_upper_seq,error_code,created_at,finished_at,model_id,agent_id) SELECT * FROM runs_backup;
CREATE INDEX runs_queue ON runs(status,created_at);
CREATE INDEX runs_agent ON runs(agent_id,status);
CREATE INDEX runs_group ON runs(group_id,status);
CREATE UNIQUE INDEX one_active_run_per_session ON runs(session_id) WHERE status='running';
DROP TABLE runs_backup;
DROP TABLE sessions_backup;
DROP TABLE conversations_backup;

ALTER TABLE messages ADD COLUMN author_agent_id TEXT REFERENCES agents(id);
ALTER TABLE messages ADD COLUMN mentions TEXT NOT NULL DEFAULT '[]';
UPDATE messages SET author_agent_id=(SELECT agent_id FROM conversations WHERE id=messages.conversation_id) WHERE role='assistant';
CREATE TABLE message_submissions (
 conversation_id TEXT NOT NULL REFERENCES conversations(id),
 idempotency_key TEXT NOT NULL,
 message_id TEXT NOT NULL UNIQUE REFERENCES messages(id),
 PRIMARY KEY(conversation_id,idempotency_key)
);
INSERT INTO message_submissions SELECT conversation_id,idempotency_key,message_id FROM runs;
CREATE TABLE inbox (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 session_id TEXT NOT NULL REFERENCES sessions(id),
 message_id TEXT NOT NULL REFERENCES messages(id),
 run_id TEXT REFERENCES runs(id),
 acknowledged INTEGER NOT NULL DEFAULT 0 CHECK(acknowledged IN (0,1)),
 UNIQUE(session_id,message_id)
);
CREATE INDEX inbox_pending ON inbox(session_id,acknowledged,id);
CREATE TABLE context_batch_items (
 run_id TEXT NOT NULL REFERENCES runs(id),
 message_id TEXT NOT NULL REFERENCES messages(id),
 position INTEGER NOT NULL,
 PRIMARY KEY(run_id,message_id),
 UNIQUE(run_id,position)
);
CREATE TABLE session_context_items (
 session_id TEXT NOT NULL REFERENCES sessions(id),
 message_id TEXT NOT NULL REFERENCES messages(id),
 position INTEGER NOT NULL,
 PRIMARY KEY(session_id,message_id),
 UNIQUE(session_id,position)
);
