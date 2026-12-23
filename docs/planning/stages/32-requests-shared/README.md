# Stage 32: change requests, shared files, contract state

Builds on stage 31 (scoped sessions). Decision record: ADR 0022.

## Delivered
- `change_request` / `request_status` ledger kinds, MCP `file_change_request` and
  `resolve_change_request`, `blocks_source` readiness line, brief, build order and inbox surfaces.
- `shared_paths` config, `ambit config shared-path add`, scope kind `shared`, drift ownership.
- `contract_confirm`, `confirm_contract`, derived contract state in readiness and brief.
- `caused_by` on proposals and amendment records on accept.
- UI: requests with accept, decline and done in the node panel and inbox; contract line; shared
  files in the method sheet; "answers" chip on proposals.

## Not in this stage
Provisional apply of amendments; recording status changes as records.
