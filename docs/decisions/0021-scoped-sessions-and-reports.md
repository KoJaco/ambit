# 0021: Node-scoped MCP sessions, agent evidence and reports

## Date
2026-12-23

## Summary
A subagent gets an ambit MCP server confined to one node. It reads the whole model and writes
records about that node only. What it posts is labelled with where it came from, and an agent's
own word never stands in for an ambit-run or CI check when the architect marks a node done. A
document it cannot write as a file travels as a `report` record and is promoted by the architect
or a human.

## Decision
1. **Scope is a launch flag, not authentication.** `ambit mcp --node ID [--actor NAME]` (or
   `AMBIT_NODE`, `AMBIT_ACTOR`) confines writes to that node; ambit refuses to start when the node
   does not exist. Like actor and role (0018) it is a label the harness sets. Anything that can
   run `ambit` can drop the flag. The guard stops mistakes and wrong-node writes, not an attacker.
2. **Scoped tool set.** All read tools, plus `record_claim`, `record_observation`, `record_report`,
   `record_review`, `record_finding`, `resolve_finding`, `record_decision` (own node),
   `record_change_note` (serving only that node), `run_verify` (own node) and `update_node_status`
   (own node, never `done`). Not registered: authoring and proposal tools, `set_constraints`,
   `set_part`, `check_dependents` (it records proofs on other nodes), `accept_proposal`,
   `promote_record`. Another node's needs go through change requests (stage 32).
3. **Origin.** Observations and verify runs carry `origin`: `ambit` (run by ambit), `ci` (posted by
   the CLI for CI) or `agent` (posted over MCP; the caller cannot set it). Readiness lines show
   `origin`, `self_reported` and `corroborated`. The architect done policy ignores a self-reported
   pass for verify, scope and deliverables unless an ambit or CI observation of the same check at
   the same commit also passed. The human done path is unchanged and shows the label.
4. **Reports.** A `report` record holds `title` and a markdown `text` (64 KB cap) for one node.
   `promote_record` (unscoped `--role architect` only) and `POST /ledger/promote` (a human) write
   it to a path equal to or under a declared deliverable of the report's node. Paths must be
   repo-relative, outside `.arch`, free of traversal and symlink escapes; a differing existing file
   is refused unless the human passes `overwrite`. Re-promoting identical content returns the
   existing `promotion` record. The inbox lists unpromoted reports.
5. **Wiring.** `ambit mcp-config --node ID` prints the `.mcp.json` entry; `ambit brief export`
   adds a "Your ambit tools" section to each node brief.

## Consequences
- The architect relays less: claims, findings and documents reach the ledger directly.
- Self-reported evidence is visible and honest instead of silently trusted or discarded.
- Because scope is unauthenticated, CI and branch protection stay the backstop.

## Not in this stage
Change requests, shared files and contract state (32).
