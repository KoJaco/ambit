# 0018: Evidence ledger

## Date
2026-12-01

## Summary
Ambit stores review, finding, verify, decision and change evidence per node as committed,
immutable, one-file-per-record JSON under `.arch/ledger/`, and gates `done` on it.

## Decision
1. Ambit stores and shows evidence. It does not review, judge or run reviewers. Reviews come from fresh-context reviewers; the audit found they are what catches defects.
2. Records are committed (not gitignored) and never edited: one file per record, status changes are new records. Parallel worktrees add files and cannot conflict.
3. The write tools are append-only and open to subagents; the MCP role split stays advisory (no enforcement), as with every other tool.
4. `done` is refused while a blocker finding or unanswered decision names the node, and (for review-required or high-risk nodes) without an approve review, and (with verify commands) without passing verify evidence. Humans may override with a reason; the override is itself a record.
5. Verify and review evidence is not tied to a commit yet. `commit` is stored for the reader; stale evidence is not detected.

## Rationale
Source: `docs/planning/stages/22-honest-checks/audit-2026-12.md`. Checks never caught a serious defect; reviewers did. The missing piece was a durable, shared place for what was verified, by whom, and what is still open, plus making absence loud.

## Impact
- New `internal/core/ledger.go`, MCP tools, HTTP routes, brief section, contract `docs/contracts/ledger.md`.
- A human clicking done on a node with verify commands now needs passing verify records or an override. This is intended friction.
- Repos gain a committed `.arch/ledger/` directory.

6. Text that disagrees with the design is tracked, not guessed: a `text_sync` finding or answer fingerprints the affected nodes' text, and the debt clears only when that text changes or the finding is closed (stage 25).
7. Cross-node proof is an `edge_proof` record on the dependency, written by `check_dependents`. It is shown, not gated (stage 25).

## Follow-ups
- [ ] Tie approve reviews and verify runs to a commit and flag stale evidence.
- [ ] SSE event for ledger changes.
- [ ] Cap or archive old verify_run records.

- [ ] Read cost: cache or index the ledger instead of parsing every file under the model lock.
- [ ] Gate `create_node` with status done (proposal and POST /nodes).
- [ ] Frontend: show the 409 text on save and offer an override (stage 24).

- [ ] **Attribution when multiple users are supported.** Every record written through the UI has `by: "ui"`, so a recorded override, approval or answer does not say who did it, and the override is the one bypass the gate allows. When ambit supports more than one user, record the real identity on every human action (at least overrides, reviews, finding status and decision answers), show it in the inbox and evidence timeline, and decide whether overrides need a role. Until then `by` is a label, not an identity.

## References
- [`docs/contracts/ledger.md`](../contracts/ledger.md)
- ADR 0015 (completion policy), 0017 (auto-accept audit)
