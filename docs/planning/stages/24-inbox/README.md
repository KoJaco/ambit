# Stage 24: human inbox

**Status:** in progress (2026-12-01). Functional UI only; the owner restyles it later.

## What this stage proves
A person can clear what is waiting on them from one place, with ids next to names and the cost of each item ("blocking N nodes"). Source: [`../22-honest-checks/audit-2026-12.md`](../22-honest-checks/audit-2026-12.md).

## Depends on
Stage 23 (ledger, `GET /findings`, `override`).

## In scope
`blocks_count` on build items; `inbox.ts` (pure, tested), Inbox sheet with in-place actions; id chips and an id-or-name filter; Evidence section in the inspector.

## Out of scope
Visual polish, a proposals list inside the inbox (proposals keep their own review sheet), SSE for ledger changes (sheets refetch on model events and Refresh), auto-accept extension (stage 25).

## Release gate
The human clears a wave from the inbox without leaving it.
