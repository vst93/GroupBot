-- Explicit native-development databases only until deployment migration qualifies.
-- No legacy transcript, model setting or receipt is converted into native history.
PRAGMA defer_foreign_keys=ON;

CREATE TABLE native_profiles (
 id TEXT NOT NULL,
 generation INTEGER NOT NULL CHECK(generation > 0),
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL,
 binary_path TEXT NOT NULL,
 cwd TEXT NOT NULL,
 agent_dir TEXT NOT NULL DEFAULT '',
 trust_mode TEXT NOT NULL CHECK(trust_mode='personal_trusted_local'),
 max_run_seconds INTEGER NOT NULL CHECK(max_run_seconds BETWEEN 5 AND 3600),
 created_at TEXT NOT NULL,
 PRIMARY KEY(id,generation)
);
CREATE INDEX native_profiles_owner ON native_profiles(owner_id,id,generation);

CREATE TABLE agents_native_backup AS SELECT * FROM agents;
DROP TABLE agents;
CREATE TABLE agents (
 id TEXT PRIMARY KEY,
 owner_id TEXT NOT NULL,
 name TEXT NOT NULL,
 instructions TEXT NOT NULL DEFAULT '',
 runtime TEXT NOT NULL CHECK(runtime IN ('mock','pi','codex','pi-native')),
 archived INTEGER NOT NULL DEFAULT 0 CHECK(archived IN (0,1)),
 created_at TEXT NOT NULL,
 model_id TEXT NOT NULL DEFAULT '',
 CHECK((runtime IN ('mock','pi-native') AND model_id='') OR (runtime IN ('pi','codex') AND model_id<>''))
);
INSERT INTO agents SELECT * FROM agents_native_backup;
DROP TABLE agents_native_backup;
CREATE INDEX agents_owner ON agents(owner_id,archived);

CREATE TABLE native_agent_profiles (
 agent_id TEXT PRIMARY KEY REFERENCES agents(id),
 generation INTEGER NOT NULL CHECK(generation > 0),
 profile_id TEXT NOT NULL,
 profile_generation INTEGER NOT NULL,
 FOREIGN KEY(profile_id,profile_generation) REFERENCES native_profiles(id,generation)
);

CREATE TABLE sessions_native_backup AS SELECT * FROM sessions;
DROP TABLE sessions;
CREATE TABLE sessions (
 id TEXT PRIMARY KEY,
 conversation_id TEXT NOT NULL REFERENCES conversations(id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 generation INTEGER NOT NULL DEFAULT 1 CHECK(generation > 0),
 committed_seq INTEGER NOT NULL DEFAULT 0,
 last_run_id TEXT NOT NULL DEFAULT '',
 UNIQUE(conversation_id,agent_id,generation)
);
INSERT INTO sessions SELECT * FROM sessions_native_backup;
DROP TABLE sessions_native_backup;

CREATE TABLE native_sessions (
 session_id TEXT PRIMARY KEY REFERENCES sessions(id),
 profile_id TEXT NOT NULL,
 profile_generation INTEGER NOT NULL,
 -- Relative to GroupBot's own native session directory, not a user's terminal session.
 reference TEXT NOT NULL UNIQUE,
 native_id TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL CHECK(state IN ('new','ready','busy','degraded','quarantined','retired')),
 error_code TEXT NOT NULL DEFAULT '',
 FOREIGN KEY(profile_id,profile_generation) REFERENCES native_profiles(id,generation)
);

-- Current-turn delivery, not another model context/history table. No automatic retry.
CREATE TABLE native_deliveries (
 run_id TEXT PRIMARY KEY REFERENCES runs(id),
 state TEXT NOT NULL CHECK(state IN ('pending','submitted','accepted','settled','unknown')),
 attempt INTEGER NOT NULL DEFAULT 0 CHECK(attempt BETWEEN 0 AND 1),
 updated_at TEXT NOT NULL
);
