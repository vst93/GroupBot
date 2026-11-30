ALTER TABLE context_batches ADD COLUMN omitted_memories INTEGER NOT NULL DEFAULT 0;
CREATE TABLE memories (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 scope_type TEXT NOT NULL CHECK(scope_type IN ('global','agent','group','membership','session')),
 scope_agent_id TEXT REFERENCES agents(id),
 scope_group_id TEXT REFERENCES groups(id),
 scope_session_id TEXT REFERENCES sessions(id),
 origin_group_id TEXT REFERENCES groups(id),
 origin_conversation_id TEXT REFERENCES conversations(id),
 kind TEXT NOT NULL CHECK(kind IN ('fact','preference','experience','decision','procedure','relationship','observation')),
 content TEXT NOT NULL,
 source_refs TEXT NOT NULL DEFAULT '[]',
 author_agent_id TEXT REFERENCES agents(id),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
 status TEXT NOT NULL CHECK(status IN ('candidate','active','superseded','archived')),
 sensitivity TEXT NOT NULL CHECK(sensitivity IN ('normal','sensitive','restricted')),
 supersedes_id TEXT REFERENCES memories(id) ON DELETE SET NULL,
 tags TEXT NOT NULL DEFAULT '[]',
 content_hash TEXT NOT NULL,
 CHECK(NOT (origin_group_id IS NOT NULL AND origin_conversation_id IS NOT NULL)),
 CHECK(scope_type='agent' OR (origin_group_id IS NULL AND origin_conversation_id IS NULL)),
 CHECK(
  (scope_type='global' AND scope_agent_id IS NULL AND scope_group_id IS NULL AND scope_session_id IS NULL) OR
  (scope_type='agent' AND scope_agent_id IS NOT NULL AND scope_group_id IS NULL AND scope_session_id IS NULL) OR
  (scope_type='group' AND scope_agent_id IS NULL AND scope_group_id IS NOT NULL AND scope_session_id IS NULL) OR
  (scope_type='membership' AND scope_agent_id IS NOT NULL AND scope_group_id IS NOT NULL AND scope_session_id IS NULL) OR
  (scope_type='session' AND scope_agent_id IS NULL AND scope_group_id IS NULL AND scope_session_id IS NOT NULL)
 )
);
CREATE INDEX memories_owner_scope ON memories(owner_id,scope_type,scope_agent_id,scope_group_id,scope_session_id,status,updated_at);
CREATE INDEX memories_origin ON memories(scope_agent_id,origin_group_id,origin_conversation_id,status);
CREATE UNIQUE INDEX memories_live_scope_content_unique ON memories(owner_id,scope_type,COALESCE(scope_agent_id,''),COALESCE(scope_group_id,''),COALESCE(scope_session_id,''),COALESCE(origin_group_id,''),COALESCE(origin_conversation_id,''),content_hash) WHERE status IN ('candidate','active');
CREATE TABLE context_batch_memories (
 run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
 memory_id TEXT NOT NULL,
 revision INTEGER NOT NULL,
 position INTEGER NOT NULL,
 PRIMARY KEY(run_id,memory_id)
);
CREATE TABLE memory_sources (
 memory_id TEXT NOT NULL REFERENCES memories(id) ON DELETE CASCADE,
 source_type TEXT NOT NULL CHECK(source_type IN ('message','task','memory')),
 source_id TEXT NOT NULL,
 position INTEGER NOT NULL,
 PRIMARY KEY(memory_id,source_type,source_id)
);
CREATE TABLE memory_audit (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 memory_id TEXT NOT NULL,
 owner_id TEXT NOT NULL,
 actor_agent_id TEXT,
 action TEXT NOT NULL,
 from_revision INTEGER,
 to_revision INTEGER,
 content_hash TEXT NOT NULL,
 occurred_at TEXT NOT NULL
);
CREATE INDEX memory_audit_memory ON memory_audit(memory_id,id);
CREATE VIRTUAL TABLE memory_fts USING fts5(content,tags,content='memories',content_rowid='rowid',tokenize='trigram');
CREATE TRIGGER memories_fts_insert AFTER INSERT ON memories BEGIN
 INSERT INTO memory_fts(rowid,content,tags) VALUES(new.rowid,new.content,new.tags);
END;
CREATE TRIGGER memories_fts_delete AFTER DELETE ON memories BEGIN
 INSERT INTO memory_fts(memory_fts,rowid,content,tags) VALUES('delete',old.rowid,old.content,old.tags);
END;
CREATE TRIGGER memories_fts_update AFTER UPDATE OF content,tags ON memories BEGIN
 INSERT INTO memory_fts(memory_fts,rowid,content,tags) VALUES('delete',old.rowid,old.content,old.tags);
 INSERT INTO memory_fts(rowid,content,tags) VALUES(new.rowid,new.content,new.tags);
END;
