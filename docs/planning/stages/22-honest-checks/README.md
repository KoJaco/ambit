# Stage 22: honest checks

**Status:** in progress (2026-12-01)

## What this stage proves
No check reports green when it checked nothing. Source: [`audit-2026-12.md`](audit-2026-12.md).

## Depends on
Stage 21 (verify, deliverables, build order).

## In scope
- A `state` of `pass | fail | not_run | not_configured` on `check_done`, `run_verify`,
  `check_dependents` and `check_deliverables`; `pass` stays for older clients.
- `check_done` lists per-check states and runs verify only with `run_verify: true`.
- Committed work on trunk is `not_configured`, not a warning.
- `verify-runnable` lint rule for tools that are not installed.
- `ready_now` gains `startable` and `in_flight`.
- Runbook note on worktrees outside the project root.

## Out of scope
Persisted evidence (stage 23), UI (stage 24), `base: node` start-commit tracking (stage 25 if still wanted),
directory deliverables requiring every child (a directory deliverable names a directory, not its children).

## Release gate
Every vacuous input in the audit returns `not_configured` or `not_run`; `go test ./... -race` green.

## Links
[`tasks.md`](tasks.md) · [`test-plan.md`](test-plan.md) · [`slice-log.md`](slice-log.md) · [`docs/contracts/mcp-tools.md`](../../../contracts/mcp-tools.md)
