# ADR 0027: Opt-in Goal Loop supervision

- Status: Accepted for bounded P0 engineering work
- Date: 2026-12-02

## Context

Durable Goal scheduling needs failure backoff and a deterministic stop condition for prolonged stalls. Those controls must not turn existing Goals or databases into unattended agents by default, and uncertain external effects must never be replayed automatically.

## Decision

- Add `023_goal_loop_supervision.sql` only on the explicit native-development migration line.
- Owners explicitly configure a Goal failure limit, exponential backoff base/cap, and optional no-progress deadline. Configuration is revisioned and event-audited.
- A settled known failure increments the Goal counter and gates future scheduler claims until the bounded backoff expires. Reaching the failure limit pauses the Goal; this does not retry the failed Job. Successful Task completion resets failures and advances last progress.
- The periodic Go watchdog checks only configured Goals. A stale Goal with persisted pending work and no active/interrupted Run or leased Job is paused with an auditable reason. It creates no work and makes no model call while idle.
- Owner `/resume` is required to resume a paused Goal and resets supervision counters. Interrupted/unknown work remains unreplayed and prevents watchdog interpretation as a safe idle state.

## Consequences and limits

This is deterministic state supervision, not semantic progress measurement, process/resource supervision, or unattended-operation qualification. Artifact records remain claims and actual task test execution is not verified. Drive-triggered work and Human Inbox presentation remain incomplete. The default database is not migrated and no unattended loop is enabled.

Evidence: [v3-p0-autonomy-loop-supervision.json](../evidence/v3-p0-autonomy-loop-supervision.json).
