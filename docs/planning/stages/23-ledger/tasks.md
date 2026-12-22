# Stage 23 tasks

Working list. Status is mirrored in [`checklist.md`](../../checklist.md).

## 23.1 Store and schemas
- [x]

**Touches:** `internal/core/ledger.go`.

**Done when:** records append as new files, read back ordered, and junk or future files are skipped.

## 23.2 Completion gate
- [x]

**Touches:** `internal/core/{stage,ledger}.go`.

**Done when:** blockers, unanswered decisions, missing approve review and missing verify evidence refuse done on the agent path; human path needs an override that is recorded.

## 23.3 MCP tools
- [x]

**Touches:** `internal/mcp/ledger.go`, `buildplan.go`.

**Done when:** the six record tools and `get_ledger` work; `run_verify` and `check_dependents` write verify_run records.

## 23.4 HTTP
- [x]

**Touches:** `internal/httpapi/ledger.go`, `write.go`.

**Done when:** `GET /ledger`, `GET /findings`, `POST /ledger/{kind}`, and `override` on PATCH work.

## 23.5 Brief
- [x]

**Done when:** a node's brief lists its open findings and decisions.
