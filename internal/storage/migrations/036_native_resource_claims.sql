-- Native resource occupancy is committed with the Session writer claim.
-- A retained row remains exclusive until external ownership is reconciled.
CREATE TABLE native_execution_resources (
 run_id TEXT NOT NULL REFERENCES native_execution_claims(run_id),
 resource_kind TEXT NOT NULL,
 resource_key TEXT NOT NULL,
 exclusive INTEGER NOT NULL CHECK(exclusive IN (0,1)),
 state TEXT NOT NULL CHECK(state IN ('open','released','retained')),
 created_at TEXT NOT NULL,
 released_at TEXT,
 PRIMARY KEY(run_id,resource_kind,resource_key)
);
CREATE INDEX native_execution_resources_run ON native_execution_resources(run_id,state);
CREATE UNIQUE INDEX native_open_exclusive_resource
 ON native_execution_resources(resource_kind,resource_key)
 WHERE exclusive=1 AND state IN ('open','retained');
