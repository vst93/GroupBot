-- Explicit native-development groups only; existing groups keep their executor.
CREATE TABLE native_groups (
 group_id TEXT PRIMARY KEY REFERENCES groups(id)
);
CREATE TABLE native_membership_revocations (
 group_id TEXT NOT NULL REFERENCES native_groups(group_id),
 agent_id TEXT NOT NULL REFERENCES agents(id),
 binding_generation INTEGER NOT NULL,
 PRIMARY KEY(group_id,agent_id)
);
-- Immutable business message events, not native model history.
CREATE TABLE native_message_events (
 message_id TEXT PRIMARY KEY REFERENCES messages(id),
 group_id TEXT NOT NULL REFERENCES native_groups(group_id),
 root_message_id TEXT NOT NULL REFERENCES messages(id),
 revision INTEGER NOT NULL DEFAULT 1 CHECK(revision=1),
 priority INTEGER NOT NULL CHECK(priority IN (10,100))
);
CREATE TABLE native_message_deliveries (
 session_id TEXT NOT NULL REFERENCES native_sessions(session_id),
 message_id TEXT NOT NULL REFERENCES native_message_events(message_id),
 state TEXT CHECK(state IN ('pending','submitted','accepted','settled','unknown')),
 exclusion TEXT NOT NULL DEFAULT '' CHECK(exclusion IN ('','native_self_origin','not_selected')),
 run_id TEXT REFERENCES runs(id),
 fence INTEGER NOT NULL DEFAULT 0 CHECK(fence>=0),
 attempt INTEGER NOT NULL DEFAULT 0 CHECK(attempt BETWEEN 0 AND 1),
 updated_at TEXT NOT NULL,
 PRIMARY KEY(session_id,message_id),
 CHECK((exclusion='' AND state IS NOT NULL) OR (exclusion IN ('native_self_origin','not_selected') AND state IS NULL AND run_id IS NULL AND attempt=0))
);
CREATE INDEX native_message_pending ON native_message_deliveries(session_id,state,run_id);
CREATE INDEX native_message_run ON native_message_deliveries(run_id,fence);
