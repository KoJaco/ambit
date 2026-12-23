# Stage 29: readiness, staleness, milestones

Builds on stage 28 (observations, commit binding, acknowledge). Decision record: ADR 0019, section
"Stage 29: readiness".

## Delivered
- `get_readiness` / `GET /api/nodes/{id}/readiness` / `ambit readiness`: evidence lines per kind with
  state, commit, stale and acknowledged flags; `unmet`, `done_blockers`, `may_set`, `milestones`.
- Staleness by scope diff since the line's commit (`git diff -w`), warning only.
- `acknowledge` read: hides staleness until the scope changes again.
- `check_done` removed (tool, core, tests); briefs, method next steps, tool descriptions and docs now
  point at observe, then `get_readiness`.
- Milestone `scope`, per-milestone readiness, lint rule `milestone-scope`.
- Node panel shows the lines with stale and acknowledged badges and an Acknowledge action.

## Not in this stage
`releases_on`, inbox changes, architect done policy (30); MCP write tools and scoped sessions (31);
change requests (32).
