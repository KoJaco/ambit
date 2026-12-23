# Stage 30: inbox, release policy, architect done

Builds on stage 29 (readiness). Decision record: ADR 0020.

## Delivered
- `releases_on` (`merged` | `accepted`, derived from risk when unset); a merge record frees dependents
  of a `merged` node without changing its status. Build order, brief, readiness and UI show it.
- `needs_owner` finding status: leaves the agent's list, shows with its reason in the owner's inbox,
  still blocks done.
- Server inbox: `GET /inbox`, MCP `list_inbox`, rows for decisions, owner questions, findings, text
  drift, reviews, gates and pending proposals, each with assignee and `blocks_count`.
- MCP sessions stamp `actor` and `role`; `done_policy.architect_may_mark_done` and
  `ambit config done-policy architect on|off`; `UpdateStatusAs`.
- UI: inbox from the server (owner and proposal rows with accept/reject), node search by name or id,
  ids beside names, `releases_on` control, release badges, done policy shown read-only.

## Not in this stage
MCP write tools for claims and observations, scoped subagent sessions (31); change requests and
shared files (32); provisional release; recording status changes as records.
