-- Older scheduler rows may have been created with task_id only, losing Goal/Mission gating.
UPDATE scheduler_jobs
SET goal_id=(SELECT t.goal_id FROM tasks t WHERE t.id=scheduler_jobs.task_id)
WHERE goal_id IS NULL
  AND task_id IS NOT NULL
  AND EXISTS(SELECT 1 FROM tasks t WHERE t.id=scheduler_jobs.task_id AND t.goal_id IS NOT NULL);
