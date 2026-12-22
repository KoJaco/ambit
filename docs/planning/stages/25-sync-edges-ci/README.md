# Stage 25: sync debt, edge proofs, CI

**Status:** in progress (2026-12-01)

## What this stage proves
Stale text is visible, cross-node proof has a home, unowned plumbing changes are recorded, and CI can post evidence. Source: [`../22-honest-checks/audit-2026-12.md`](../22-honest-checks/audit-2026-12.md).

## Depends on
Stages 23 and 24.

## In scope
`text_sync` and the `text-stale` lint, brief warning, inbox row; `edge_proof` from `check_dependents`; change notes covering out-of-scope files and shared-manifest guidance in `check_done`; `ambit ledger post|list` and a CI runbook; `get_node_round`.

## Out of scope
A `done` gate on edge proofs (shown only), a `base: node` start-commit tracker, auto-accept rules for text syncs, and the second-project run (needs a person; see `docs/handoffs/stage-25-review-needed.md`).

## Release gate
The stale-contract case (a decision replaces the text a contract says) is flagged on the node, in lint, in its brief and in the inbox, and clears when the text is edited.
