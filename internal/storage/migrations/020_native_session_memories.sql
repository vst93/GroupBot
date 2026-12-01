-- Provenance for records exposed to a native Session; memory_id intentionally
-- has no FK so deletion retains invalidation history until the Session is retired.
CREATE TABLE native_session_memories (
 session_id TEXT NOT NULL REFERENCES native_sessions(session_id) ON DELETE CASCADE,
 memory_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 exposed_at TEXT NOT NULL,
 PRIMARY KEY(session_id,memory_id,revision)
);
CREATE INDEX native_session_memories_memory ON native_session_memories(memory_id,session_id);
