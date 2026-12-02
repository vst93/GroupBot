CREATE TABLE feishu_bindings (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
 chat_id TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','revoked')),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 UNIQUE(owner_id,chat_id)
);
CREATE INDEX feishu_bindings_group ON feishu_bindings(owner_id,group_id,status);
