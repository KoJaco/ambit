# Stages 22 to 25: review needed

Branches `stage/22-honest-checks` to `stage/25-sync-edges-ci`, stacked in that order. Nothing is pushed or merged. Source and plan: `docs/planning/stages/22-honest-checks/audit-2026-12.md`.

## Do this first
1. Review and merge in order (22, 23, 24, 25); each branch is based on the one before.
2. Run `make build` and start `ambit start`; open the **Inbox** in the control bar.
3. Run the flow on a **second project that is not a data pipeline** (the audit's caveat): record a finding over MCP, answer a decision, try to mark a review-required node done, post a CI verify run. Note what felt wrong.

## Decisions made for you
| Decision | Default chosen | Why |
| --- | --- | --- |
| `check_done` runs verify | Never; agents call `run_verify` | `check_done` is annotated read-only; running shell commands there would let subagents execute them |
| Ledger location | Committed `.arch/ledger/`, one file per record | No merge conflicts across worktrees |
| Humans and `done` | Gated by ledger, override with a recorded reason | The bypass is itself evidence |
| Review-required nodes | Need an approve review before done (humans too) | Matches the audit: reviews are what catch defects |
| Verify evidence | Needed when a node has verify commands | Makes absence loud |
| Edge proofs | Shown, not gated | Needs your call on which edges matter |

## Known gaps
- Evidence is not tied to a commit: a pass stays a pass after the code changes.
- Ledger reads parse every record under the model lock; fine for small ledgers.
- `POST /nodes` and proposal `create_node` can create a node as done without the gate.
- Overrides and other UI actions are recorded with `by: "ui"`, not a person. To fix when multiple users are supported (ADR 0018 follow-up).
- The UI is functional only; styling is yours. UI changes the owner asked for are in `docs/planning/ui-todo.md`.
- The demo model session on port 8081 runs an older binary.
