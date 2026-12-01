# Stage 23: evidence ledger

**Status:** in progress (2026-12-01)

## What this stage proves
Evidence about a node is durable, shared across worktrees, and read by the completion gate. Source: [`../22-honest-checks/audit-2026-12.md`](../22-honest-checks/audit-2026-12.md).

## Depends on
Stage 22 (check states).

## In scope
Ledger store, schemas, MCP append and read tools, auto-recorded verify runs, completion gate (agent and human with override), HTTP routes, brief section. Contract: [`ledger.md`](../../../contracts/ledger.md). Decision: [`0018`](../../../decisions/0018-evidence-ledger.md).

## Out of scope
UI (stage 24), edge proofs and CI posting (stage 25), commit-tied evidence.

## Release gate
A node with an open blocker cannot reach `done` by MCP or HTTP without a recorded override.
