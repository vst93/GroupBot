# ADR 0025: Task dependency gating and successor wakeup

- Status: Accepted for the bounded P0 engineering slice
- Date: 2026-12-02

## Context

The existing Goal/Task/Artifact and durable scheduler foundation had no persisted Task dependency relation. A scheduler Job could therefore target a Task before prerequisites were complete, and completing a prerequisite did not automatically wake the next Task.

## Decision

- Add migration `021_task_dependencies.sql` on the explicit native-development migration line; do not alter historical migration checksums or enable migration for existing/default databases.
- Dependencies must reference existing Tasks in the same Group and Goal, are limited to 32, and reject duplicate/self/cancelled references. This creation model points only to prior Tasks, preventing dependency cycles without graph rewriting.
- Both scheduler enqueue and claim enforce prerequisite completion. Task completion enqueues newly ready successor work in the same SQLite transaction as the completion event, with a stable per-successor event key.
- Successor work is routed to the Agent that completed the final prerequisite. It remains ordinary durable scheduler work and remains subject to Group/Goal/Mission pause gates.
- Legacy/default stores retain dependency-free behavior and reject dependency configuration until explicitly migrated in the native development path.

## Consequences and limits

This demonstrates deterministic dependency progression and recovery foundations, not a fully autonomous Group Loop. Artifact records are still claims, not proof that a test actually executed. Failure backoff, no-progress pause, budget reservation/unknown-cost enforcement, Drive scheduling, routing policy, and real-model/long-running evidence remain unimplemented. The migration is not qualification to change a production/default database or enable unattended execution.

Evidence: [v3-p0-autonomy-dependencies.json](../evidence/v3-p0-autonomy-dependencies.json).
