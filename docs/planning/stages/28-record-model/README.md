# Stage 28: record model, commit binding, trailer

**Status:** built, in review (2026-12-23)

## What this stage proves
Evidence is tied to commits and to nodes, ambit-run checks are recorded as observations in four
states, the environment is part of the record, and a renamed node keeps its evidence.
Decision: [`0019`](../../decisions/0019-ledger-observations-and-commit-binding.md).

## Depends on
Stages 22–25 (ledger, honest checks, inbox) and 27 (hygiene).

## In scope
Schema 2 and the new kinds; commit validation and dirty stamping; rename aliases; the read cache;
`Ambit-Node` trailers, the prepare-commit-msg hook and `ambit attribution`; node `requires`, the
environment fingerprint and the `verify-requires` lint; `ambit ledger observe` and `post` for the
new kinds; `merge` with `repo_verify`.

## Out of scope
Readiness and staleness reading (29), `releases_on`, inbox and the architect done policy (30),
MCP write tools for subagents (31), change requests (32), removing `check_done` (29).

## Release gate
On a scratch repo: install the hook, commit with `AMBIT_NODE` set (trailer present), post an
observation and a merge, see them in `get_ledger` with the node's commit range, rename the node
and still see its records, and a verify run on a machine missing a required tool is
`not_runnable` with the reason and a fingerprint.
