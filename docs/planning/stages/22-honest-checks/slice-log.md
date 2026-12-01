# Stage 22 slice log

## 2026-12-01: implementation
- `state` added to four reports; `pass` kept. On `check_done`, `pass` still means "no problems found" so the completion flow is unchanged; `state` is the evidence level.
- Decision: verify runs in `check_done` only with `run_verify: true` (ADR 0015 opt-in). Owner decision to revisit once the ledger exists.
- The trunk warning fired on any checkout where HEAD equals the merge-base, including a fresh feature worktree. It now applies only on main/master or with no trunk.
- Not done: `base: node` start-commit tracking; no warning yet for a worktree outside the project root (documented only).
- Review (fresh-context): `check_done` is annotated read-only, so `run_verify` was removed from the MCP tool (core option kept for internal callers). Agents call `run_verify` themselves. `CheckDependents` skips (cap or time budget) now give `not_run`, not `pass` or `fail`. Compact build order keeps `startable` and `in_flight`. Unrelated history and detached HEAD count as an unreliable base. Tool descriptions and a "changed in stage 22" note added.
- Open: `assigned` nodes count as startable; `parallel_set` may include in-flight nodes; brief wording "once check_done passes" not yet reworded.
