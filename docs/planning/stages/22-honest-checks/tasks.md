# Stage 22 tasks

Working list. Status is mirrored in [`checklist.md`](../../checklist.md).

## 22.1 Tri-state results
- [x]

**Touches:** `internal/core/{checkstate,verify,deliverables,done}.go`.

**Done when:** empty verify list, `declared: 0`, no dependents and all-skipped dependents are `not_configured` with `pass: false`.

## 22.2 check_done evidence level
- [x]

**Touches:** `internal/core/done.go`, `internal/mcp/{direct,server}.go`.

**Done when:** `state` is `pass` only with changed files and verify run and passed; `run_verify` is opt-in.

## 22.3 Trunk base
- [x]

**Touches:** `internal/core/done.go`.

**Done when:** a checkout on trunk reports `scope: not_configured`; a feature worktree with nothing committed does not.

## 22.4 Deliverables self-report
- [x]

**Done when:** zero declared is never pass. Existence and non-empty were already checked.

## 22.5 verify-runnable lint
- [x]

**Touches:** `internal/core/lint.go`, `methods/*.json`.

**Done when:** a verify command naming a missing binary is an advisory finding.

## 22.6 ready_now split
- [x]

**Touches:** `internal/core/buildorder.go`, frontend types.

**Done when:** `startable` and `in_flight` partition the agent-ready and started parts of `ready_now`.

## 22.7 Worktree deny-rule note
- [x]

**Touches:** `docs/runbooks/using-ambit-in-your-app.md`.

**Done when:** the runbook says worktrees outside the project root bypass relative deny rules.
