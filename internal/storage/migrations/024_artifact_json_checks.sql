-- One reproducible syntax-check receipt per immutable artifact and checker version.
CREATE TABLE artifact_json_checks (
 artifact_id TEXT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
 checker TEXT NOT NULL,
 content_hash TEXT NOT NULL,
 byte_count INTEGER NOT NULL CHECK(byte_count BETWEEN 0 AND 1048576),
 passed INTEGER NOT NULL CHECK(passed IN (0,1)),
 checked_at TEXT NOT NULL,
 PRIMARY KEY(artifact_id,checker)
);
