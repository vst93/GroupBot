CREATE TABLE native_agent_tool_policies (
 agent_id TEXT PRIMARY KEY REFERENCES agents(id),
 -- Zero means "no tool execution at all", which is the historical behaviour and
 -- the only safe default. Enabling it is an explicit Owner decision: Pi's bash
 -- tool has no command allowlist, so it runs arbitrary shell as the service
 -- account.
 allow_tools INTEGER NOT NULL DEFAULT 0 CHECK(allow_tools IN (0,1)),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 updated_at TEXT NOT NULL
);

CREATE TABLE native_group_tool_policies (
 group_id TEXT PRIMARY KEY REFERENCES groups(id) ON DELETE CASCADE,
 allow_tools INTEGER NOT NULL DEFAULT 0 CHECK(allow_tools IN (0,1)),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
 updated_at TEXT NOT NULL
);
