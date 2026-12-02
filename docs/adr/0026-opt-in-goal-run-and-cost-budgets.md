# ADR 0026: Opt-in Goal run and cost budgets

- Status: Accepted for bounded P0 engineering work
- Date: 2026-12-02

## Context

A Goal-scoped scheduler needs deterministic hard limits, while native Provider cost may be unavailable. Missing usage cannot be interpreted as zero. The project is not yet qualified for unattended execution or default-database migration.

## Decision

- Add migration `022_goal_budgets.sql` only on the explicit native-development migration line.
- Owners may configure a UTC daily scheduler Run limit, a USD cost ceiling, or both; updates use revision checks and append an event in the same SQLite transaction.
- Before leasing scheduler work, the scheduler enforces the daily Run cap including active no-Run lease reservations. A configured USD cap serializes unknown-cost outstanding dispatches to one at a time, fails closed if any Goal-scoped Run today has missing usage or null cost, and otherwise blocks at/above the cap.
- Budget-ineligible work remains queued and auditable. The scheduler continues searching, so one budget-blocked Goal does not starve independent eligible Goals.
- Default databases are not migrated and budget configuration is rejected unless the explicit native-development schema is enabled.

## Consequences and limits

The Run count reservation is transactional through the scheduler lease. The USD control is not a priced transactional reservation or provider-side rate/cost control, and is not a guarantee against spend already incurred. Usage attribution covers scheduler-linked Goal Runs and current Task claim/completion Run references, but not every historical manual Task attempt after rework. No real costs were generated. The budget does not authorize unattended operation. Failure backoff, no-progress suspension, verified test execution evidence, and complete Drive behavior remain open.

Evidence: [v3-p0-autonomy-budget.json](../evidence/v3-p0-autonomy-budget.json).
