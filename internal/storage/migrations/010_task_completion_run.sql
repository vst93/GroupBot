ALTER TABLE tasks ADD COLUMN completion_run_id TEXT REFERENCES runs(id);
