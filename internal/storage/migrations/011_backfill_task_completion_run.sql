-- Before migration 010, completed Task rows retained their last claim_run_id.
-- Backfill only exact-attempt Artifact associations; stale earlier approvals remain invalid.
UPDATE tasks
SET completion_run_id=claim_run_id
WHERE status='completed'
  AND completion_run_id IS NULL
  AND claim_run_id IS NOT NULL;
