ALTER TABLE tasks ADD COLUMN required_check TEXT NOT NULL DEFAULT ''
 CHECK(required_check IN ('','utf8-json-syntax/v1'));

CREATE VIEW passing_task_artifacts AS
 SELECT a.id, a.task_id, a.source_run_id
 FROM artifacts a JOIN tasks t ON t.id=a.task_id
 JOIN artifact_json_checks c ON c.artifact_id=a.id AND c.checker=t.required_check
 WHERE c.passed=1 AND c.content_hash=a.content_hash AND a.status IN ('submitted','approved');
