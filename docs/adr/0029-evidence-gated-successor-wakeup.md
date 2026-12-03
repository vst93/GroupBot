# ADR 0029: Evidence-gated successor wakeup

- Status: bounded P0 engineering slice; formal P0 and autonomous qualification remain open.
- Date: 2026-12-03

## Context

A dependency completion could enqueue a successor as soon as the executing Agent submitted an Artifact. That made the successor eligible before the Owner had independently reviewed the predecessor's current evidence. Artifact review happened later, and there was no durable reconciliation path for a successor whose scheduling gates were closed when review completed.

## Decision

- A dependency is ready only when its predecessor is `completed` and, for Goal or evidence-gated Tasks, an Artifact from the predecessor's latest `completion_run_id` is `approved`.
- Completing a Task records the Task and submitted Artifact but does not wake a dependent Job while the Artifact is still awaiting Owner review.
- Owner approval calls the same transactional successor enqueue path. The stable `task-dependency/{task_id}` event key keeps the operation idempotent.
- The Service runs `WakeEvidenceWaitingJobs` as a deterministic reconciliation pass. It only reads durable Task/Artifact/Group/Goal state and may insert a queued Job; it never claims a Job, starts a Run, or invokes a model. Group running state, Goal/Mission state, budget, failure backoff and native background dispatch gates remain enforced.
- Scheduler claim and the Owner Drive candidate preview repeat the evidence gate defensively, so a stale or manually inserted Job cannot bypass independent review and the Owner does not see a blocked successor as `ready`.
- Native Groups remain excluded from generic background Job claiming. Evidence approval does not expand native authority or authorize filesystem, shell, test runner or unattended execution.

## Consequences and limits

Successors wait for the independent review that the acceptance model requires, while a review arriving during a closed budget or backoff window is retained and picked up by a later rule-only reconciliation pass. Approval still records a decision and does not execute external actions. This slice does not prove real model quality, external test execution beyond existing signed receipts, production migration, long-duration autonomy or formal A24/A26 acceptance.

Evidence: [v3-p0-evidence-successor-wakeup](../evidence/v3-p0-evidence-successor-wakeup.json).
