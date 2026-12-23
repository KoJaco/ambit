# Stage 31: node-scoped sessions, agent evidence, reports

Decision record: ADR 0021.

## Delivered
- `ambit mcp --node ID [--actor NAME]` (`AMBIT_NODE`): reads open, writes confined to the node,
  authoring tools not registered, `update_node_status done` refused.
- MCP `record_claim`, `record_observation` (origin stamped `agent`), `record_report`, and
  architect-only `promote_record`.
- `origin` on observations and verify runs; readiness `self_reported` / `corroborated`; architect
  done policy refuses an uncorroborated self-reported pass.
- `report` and `promotion` ledger kinds, `POST /ledger/report`, `POST /ledger/promote`, inbox
  `report` rows.
- `ambit mcp-config`, brief export "Your ambit tools" section.
- UI: self-reported badge, actor and origin on records, Reports list with Promote, inbox report row.

## Not in this stage
Change requests, shared paths, contract state (32).
