# ADR 0028: Owner-assigned native task metadata operations

Status: bounded manual native-group engineering slice, not autonomous qualification.

Owner task creation may set `native_agent_id` to one active native group member. Existing tasks remain unassigned. Migration 028 is additive on the explicit native-development line; workspace-backed tasks cannot receive this grant. The grant authorizes organization metadata only and grants no OS, shell, test runner, approval or background execution capability.

The existing per-Run capability endpoint accepts `list_tasks`, `claim_task`, `register_artifact` and `update_task`. Writes require the assigned member, current persisted Session execution fence, open Run, active group and Goal, and matching Task claim Run. Arguments cannot supply identity. The transaction covers effects, deterministic response and audit; refused actions roll back their savepoint before recording refusal. Reusing an operation ID with changed arguments conflicts. Per-Run calls are bounded by the existing tool-call cap. Completed/revoked executions cannot replay even previously successful calls.

JSON and signed project-test criteria use the common task completion rules. The Owner remains the reviewer. Recoverable validation results from `groupbot_collaborate` return to Pi and do not permanently classify an otherwise successful Run as an OS/tool approval failure. Other denied native tools retain their existing refusal semantics.

Completion may enqueue a durable dependent Job. `ClaimJob` now explicitly excludes native groups, closing the indirect dependency-enqueue path while native background authorization is unavailable. A later slice must add bounded, opted-in native dispatch rather than lifting this gate by default. Model calls still require manual user input.

Open claims become `needs_review` when native execution finishes. Owner reset cannot override a running/interrupted Run or busy/quarantined Session. No claim from an old Run may be reused by a new Run. Asynchronous evidence submission after Run expiry currently requires explicit recovery/rework; this slice does not provide automatic retry or an evidence-wait wakeup protocol.

Evidence: [native task tools](../evidence/v3-p0-native-task-tools.json). Full Pi CLI tests use generated profiles and a loopback synthetic Provider. Real model quality, costs, workspace supervision and formal P0 acceptance remain open.
