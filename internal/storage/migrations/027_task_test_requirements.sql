ALTER TABLE tasks ADD COLUMN required_test TEXT NOT NULL DEFAULT ''
 CHECK(required_test IN ('','go-test/v1'));

CREATE INDEX artifact_test_receipts_artifact ON artifact_test_receipts(artifact_id);

DROP VIEW passing_task_artifacts;
CREATE VIEW passing_task_artifacts AS
 SELECT a.id, a.task_id, a.source_run_id
 FROM artifacts a JOIN tasks t ON t.id=a.task_id
 WHERE a.status IN ('submitted','approved')
 AND (t.required_check!='' OR t.required_test!='')
 AND (t.required_check='' OR EXISTS (
   SELECT 1 FROM artifact_json_checks c
   WHERE c.artifact_id=a.id AND c.checker=t.required_check
   AND c.passed=1 AND c.content_hash=a.content_hash
 ))
 AND (t.required_test='' OR (a.version=t.target_version AND EXISTS (
   SELECT 1 FROM artifact_test_receipts r
   WHERE r.artifact_id=a.id
   AND json_extract(r.receipt,'$.artifact_id')=a.id
   AND json_extract(r.receipt,'$.task_id')=a.task_id
   AND json_extract(r.receipt,'$.source_run_id')=a.source_run_id
   AND 'git:' || json_extract(r.receipt,'$.commit')=a.version
   AND json_extract(r.receipt,'$.command')='go test -count=1 ./...'
   AND json_extract(r.receipt,'$.exit_code')=0
 )));
