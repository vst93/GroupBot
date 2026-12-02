CREATE TABLE artifact_test_receipts (
 execution_id TEXT PRIMARY KEY,
 artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
 public_key BLOB NOT NULL CHECK(length(public_key)=32),
 receipt TEXT NOT NULL,
 recorded_at TEXT NOT NULL
);
