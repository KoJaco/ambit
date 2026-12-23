# 0020: Release policy, session actors, architect done, and the inbox

## Date
2026-12-23

## Summary
A node's dependents no longer have to wait for a human to mark it done. A node can release them
when it is merged, or only when it is accepted. Sessions over MCP carry an actor and role, so an
architect may mark done work that someone else approved. The inbox moves to the server so agents
can read it.

## Decision
1. **`releases_on`: `merged` or `accepted`.** Unset, it is derived: `accepted` for high risk,
   protected, human-gated or review-required nodes, `merged` otherwise. A node with effective
   `merged`, a `merge` ledger record and a status other than `done` frees its dependents; its status
   does not change (`needs_review` stays). `get_build_order` shows `releases_on`, `released` and
   `released_by`; readiness has a `release` block. Ambit does not weigh the merge's repo
   observations; they are shown. Changing `releases_on` is a sensitive field: a human accepts it.
   A project with no merge records behaves as before. Provisional release of unaccepted nodes stays
   deferred.
2. **Session actor and role.** `ambit mcp` stamps `actor` (`AMBIT_ACTOR`, else the role) and `role`
   (`architect` with `--role architect`, else `implementer`) on every record it writes; `by` stays the
   free-text name. Labels, not authentication (ADR 0018).
3. **Architect done policy.** `done_policy.architect_may_mark_done` (config.json, human-set with
   `ambit config done-policy architect on|off`, off by default). When on, an architect session may set
   `done` on a node in `needs_review` if the ledger gate passes, the latest approve review names an
   actor that did not commit for the node (`Ambit-Actor` trailers), and no evidence line failed, could
   not run, or is missing for verify, scope or edge. Stale evidence never blocks. An implementer
   session may never set `done` on a node that releases on acceptance. Humans are unchanged. This is
   advice enforced at the tool, not a security boundary: anyone who can edit files can edit the status.
4. **Status changes are not ledger records.** The approve review and its actor are the audit trail;
   recording each status change is left for later.
5. **`needs_owner`.** A `finding_status` an agent writes when a finding assigned to it is not its to
   close. It needs a reason, clears the agent assignee, shows in the owner's inbox with the reason, and
   is neither resolved nor waived, so the finding still blocks done.
6. **One inbox on the server.** `GET /inbox` and the `list_inbox` tool return the same rows
   (decisions, owner questions, findings, text drift, reviews, gates, pending proposals) with
   assignee and `blocks_count`; the UI no longer builds its own. The UI also gains node search by
   name or id and the id beside names, and shows `releases_on` and the done policy.

## Rationale
In the run that prompted this, the human was the bottleneck: nodes sat in `needs_review` holding up
waves, agents could not see what was assigned to them, and the architect could not record acceptance.
Releasing on merge removes the wait for low-risk work; keeping `accepted` for risky work keeps the
human where it matters.

## Impact
Additive: new optional node field, config key, finding status and read tool. Old projects load
unchanged. `update_node_status done` can now be refused for implementers on accepted-release nodes.

## Follow-ups
- Implementers cannot yet be refused done on a node they committed to when the node releases on
  merge; only accepted-release and the existing review rules apply.
- A done-policy toggle in the UI.
- Record status changes as ledger records.
- Provisional release of nodes still awaiting acceptance.
