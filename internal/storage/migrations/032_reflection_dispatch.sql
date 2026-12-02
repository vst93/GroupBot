-- Backend reflection dispatch keeps the queue lease separate from the model Run.
ALTER TABLE reflection_requests ADD COLUMN dispatch_run_id TEXT REFERENCES runs(id) ON DELETE SET NULL;
CREATE INDEX reflection_dispatch ON reflection_requests(status,dispatch_run_id);
