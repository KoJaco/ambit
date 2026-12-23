# Contract: evidence ledger

**Status:** stage 23, schema 2 in stage 28. Decisions: [`0018`](../decisions/0018-evidence-ledger.md), [`0019`](../decisions/0019-ledger-observations-and-commit-binding.md).

The ledger stores what is true about each node: reviews, findings, verify runs, owner
decisions and out-of-scope changes. Ambit stores and shows evidence; it does not review.

## Storage

One immutable JSON file per record at `.arch/ledger/<node_id>/<id>.json`. Project-wide records
(a decision with no node) live under `.arch/ledger/_project/`. The directory is committed, not
gitignored. Records are never edited or deleted by ambit: parallel worktrees only add files, so
git has nothing to conflict on. A finding is resolved by a new `finding_status` record.

Schema 2 (stage 28) is additive: schema 1 files read unchanged. Common optional fields on any
record: `actor`, `role` (labels, not an access check), `milestone`, `commit_range {base, head}`
(base exclusive), `dirty` and `diff_hash` (an observation taken with uncommitted changes),
`artifact` (a CI run id, log or file hash). A posted `commit` or `commit_range` end must exist in
the repository and is stored in full; ambit-made observations record HEAD themselves. `verify_run`
and `edge_proof` stay readable: an `observation` with source `verify` or `edge` is read as one, so
the done gate and summaries treat old and new evidence alike.

`id` is `<UTC time, microseconds>-<kind>-<8 hex>`; times are strictly increasing within a
process, and records sort by `at` then `id`. Readers skip files they cannot parse or whose kind
they do not know, so a newer schema never breaks an older reader.

## Record

```json
{"schema":1,"id":"20261201T100000.000001Z-finding-ab12cd34","kind":"finding","node_id":"svc",
 "at":"2026-12-01T10:00:00.000001Z","by":"reviewer-1","commit":"<sha>",
 "severity":"blocker","location":"pay/refund.go:42","text":"double refund on retry"}
```

| kind | required | meaning |
|---|---|---|
| `review` | node_id, verdict (`approve`/`changes`/`blocker`), by | A review of the node at `commit`; optional `finding_ids`. |
| `finding` | node_id, severity (`blocker`/`major`/`minor`), text | Something wrong. Optional `location` (path:line), `commit`. |
| `finding_status` | ref (finding id), status (`open`/`resolved`/`waived`/`needs_owner`) | Latest wins. `waived` and `needs_owner` need `reason`. `needs_owner` (an agent saying it is not theirs to close) takes no assignee, leaves the agent's list, and counts as open for the done gate. Optional `assignee: "agent"` on the others (see below). |
| `verify_run` | node_id, command, result (`passed`/`failed`/`timeout`/`not_runnable`/`not_configured`) | One command run at `commit`. Written by `run_verify` and `check_dependents`. |
| `decision` | question | An owner decision that is open. `affects` lists nodes that cannot be done until it is answered. |
| `decision_answer` | ref (decision id), answer | Answers a decision. |
| `change_note` | paths, reason, serves | An out-of-scope change made for the nodes it serves (plumbing, manifests, wiring). |
| `edge_proof` | from, to, node_id (= to), command, result | A dependent's (`from`) verify commands ran against its dependency (`to`). Written by `check_dependents`; shown on the dependency's summary (`edge_proofs`). |
| `observation` | node_id, source (`verify`/`scope`/`deliverables`/`drift`/`edge`/`repo`), state (`pass`/`fail`/`not_configured`/`not_runnable`) | A mechanical fact. `reason` is required for `not_runnable`; `command` for verify and repo; `from`/`to` for `edge`. `timeout` is `fail` with reason `timeout`. Carries `commit`, `commit_range`, `dirty`, `diff_hash` and a `fingerprint`. Written by `run_verify`, `check_dependents`, `ambit ledger observe` and CI. |
| `claim` | node_id, text | An agent's self-report. Optional `paths`, `commit`. |
| `merge` | node_id, commit | The node's work merged at `commit`; `observation_ids` link the `repo` observations taken there; optional `branch`. |
| `amendment` | node_id, ref, text | A model change that cites its source: `ref` is a decision, decision_answer or finding. |
| `acknowledge` | ref, reason | A reader saw a stale or discrepant record and accepts it; takes the node of `ref`. Stored; read by the readiness stage. |
| `rename` | from, to | Written by ambit when a rename applies. Not postable. |
| `override` | node_id, reason, by | Written when a human marks a node done despite blockers. Not postable directly. |

## Text out of date with the design (`text_sync`)

A `finding` or `decision_answer` recorded with `text_sync: true` says the spec or contract of the
node (for an answer: the decision's `node_id` and every `affects` node) must change. Ambit stores
a fingerprint of each node's text (spec plus own and relationship contracts) in `text_hashes`. A
node is `text_stale` while its fingerprint still equals one so recorded; editing the spec or a
contract changes it and clears the debt, and closing the finding (resolved or waived) clears it too.
It shows as `text_stale` in the node's ledger summary, as an advisory `text-stale` lint finding
(design-first and map-existing), as a warning at the top of the node's brief, in `GET /findings`
(`text_stale`) and as an inbox row. It never blocks `done`.

Known limits: the fingerprint includes every relationship contract the node is an endpoint of, so
editing an unrelated edge contract also clears the debt; a rename carries the debt (see Renames); a `text_sync` answer has no explicit close
(edit the text); a finding marks only its own node.

## Handing a finding to an agent (`assignee`)

A `finding_status` with `status: open` and `assignee: "agent"` hands the finding to an agent. It is
still open: the done gate and every reader treat it as before. The node's brief marks it
"ASSIGNED TO YOU", and `open_findings` carries `assignee`. A later `open` record without
`assignee` takes it back. When `resolve_finding` closes an assigned finding it requires a `reason`
(what was done) and keeps `assignee: "agent"` on the closing record; `GET /findings` lists those
as `agent_closed: [{finding, closing}]`.

Limits: nothing wakes or messages an agent. It learns of the hand-off when it next reads the
node's brief or ledger.

## Change notes and shared files

A scope observation (`ambit ledger observe --source scope`) reports a changed file outside the node's scope, with two additions: if a
`change_note` serving the node names the path, and the path is owned by a node with `shared: true`
or by no node, the file is allowed and reported as a warning naming the note; and if the path is
owned by a shared node, the problem says to record a change note. A note never covers a file another
non-shared node owns. Note paths are exact repo-relative files (no globs, no `..`, nothing absolute,
nothing under `.arch/`; `./x` is stored as `x`). Notes are not tied to a branch or commit and do not
expire, and a scope observation is evidence, not part of the done gate. When a note covers an edit the observation passes and its `reason` names the note.

## Completion gate

A node cannot be set `done` while its ledger shows any of:
- an open `blocker` finding (major and minor do not block);
- an unanswered `decision` that names the node (node_id or `affects`);
- `review: required` (or risk high) and the latest review is not `approve`;
- verify commands configured and any command's latest `verify_run` is not `passed` (`verify_state` is `not_run` or `fail`).

The agent path (`update_node_status`) fails with the completion-gate error, listing the blocking
record ids. The human path (`PATCH /nodes/{id}` with `status: done`) fails 409 with
`error` naming them, unless the body carries `override: "<reason>"`: an `override` record holding
the reason and the blockers it bypassed is written first, then the status changes. Other statuses
are not gated by the ledger. An approving review is not tied to a commit yet; `commit` is recorded
for the reader.

## MCP tools

Append-only and safe for subagents: `record_review`, `record_finding` (optional `text_sync`),
`resolve_finding`, `record_decision`, `answer_decision` (optional `text_sync`), `record_change_note`.
Read-only: `get_ledger(node_id?)` returns `{records, summary?}`, and `get_node_round(node_id)` returns
the brief, ledger summary, `done_blockers` and build state in one call. `run_verify` and `check_dependents` append `verify_run` records
(`by` is the MCP session id). The brief for a node lists its open findings and decisions.

`summary`: `{node_id, open_findings, open_decisions, latest_review?, approved, latest_verify,
verify_state, overrides, text_stale, edge_proofs}`; `verify_state` is `pass`, `fail`, `not_run` or `not_configured`.

## CLI

`ambit ledger post --kind verify_run|finding|review ...` and `ambit ledger list [--node id]`. This
is the only way to record a verify run ambit did not execute (CI). Records from the CLI have `by`
stamped `cli` or `cli:<by>` so a reader can tell them from runs ambit made itself; a `verify_run`
must name `--commit`; unknown flags are rejected. Anyone with a shell can still post one: the
ledger is evidence, not a security boundary. See the CI runbook.

## HTTP

- `GET /ledger[?node=<id>]` returns `{records, summary?}`.
- `GET /findings` returns `{findings, decisions, done_blockers, text_stale, agent_closed}`: every open finding and unanswered decision, and for each node awaiting review the reasons the done gate would refuse (absent = it would pass).
- `POST /ledger/{kind}` appends a record (`review`, `finding`, `finding_status`,
  `decision`, `decision_answer`, `change_note`; not `verify_run`, which only `run_verify` and
  `check_dependents` write, and not `override`) and returns it with 201; 400 on a bad record.
- `PATCH /nodes/{id}` gains `override` (see the gate above).

`finding_status` and `decision_answer` must name an existing finding or decision (`ref`) and take
its node, so a deleted node's items can still be closed (and are left out of `GET /findings`).
A node id recreated after deletion inherits the old node's records.

## Gate details and limits

- `PATCH /nodes/{id}` judges a move to `done` against the node as it will be after the same
  request (new `verify`, `review`, `risk`), under one lock, and writes the override record only
  after the update succeeded. A node that is already `done` is never gated, so the UI's
  save-with-status keeps working.
- Not gated: `POST /nodes` and a proposal `create_node` with `status: done`, and anything that
  edits `.arch/` files directly. The gate binds the two status paths only.
- Anyone who can reach the local API can post a review or finding: this is evidence for a human
  to read, not a security boundary.
- Records are read from disk on every call (cost grows with the ledger; see ADR 0018). Ordering
  across processes relies on wall-clock time.

No SSE event yet: clients refetch after their own writes and when node events arrive.

## Observations, environment and commits (stage 28)

`requires {tools, env}` on a node lists programs and environment variable NAMES its verify commands
need. A run that lacks any is `not_runnable` with the reason and starts nothing. Every verify
observation carries a `fingerprint`: OS, arch, ambit version, the first `--version` line of each
required tool (`missing` when absent) and which required variables were set (never values).
Required variables reach the command even when its text does not name them. The `verify-requires`
lint (advisory) flags verify commands that use a tool or variable the node does not declare.

`ambit ledger observe --source scope|deliverables|drift --node ID` runs the check and records it. A
check that examined nothing (no changed files, no deliverables declared) is `not_configured`, never
a pass. `ambit ledger post --kind merge --node ID --commit SHA` runs the `repo_verify` list from
`.arch/config.json` at that commit (the checkout must be at it) and links the `repo` observations; with
no list it records one `not_configured` observation.

## Attribution

`ambit hook install` writes prepare-commit-msg (an existing hook identical to ambit's counts as installed; a different one is refused and left alone). It adds `Ambit-Node: <id>` from `AMBIT_NODE`, else the
checkout's assignment, plus `Ambit-Actor` (`AMBIT_ACTOR`) and `Ambit-Milestone` (`AMBIT_MILESTONE`). An
existing trailer is never replaced, merge and squash messages are skipped, and the hook never blocks
a commit. `ambit attribution --node ID [--base REF] [--worktree PATH]`, `get_ledger` (with `node_id`) and
`get_node_round` list the commits carrying the node's trailer after the merge-base with trunk (config
`trunk`, else main or master), their range, commits without a trailer that only touch the node's scope
(`unattributed`, never counted) and files changed in shared nodes (`shared_touched`, not violations).
On trunk itself the merge-base is HEAD: pass a base.

## Origin, reports and promotions (stage 31)

- `origin` on `observation` and `verify_run`: `ambit`, `ci` or `agent`. Set by ambit from how the record arrived, never by the caller over MCP. Readiness lines carry `origin`, `self_reported` (agent) and `corroborated` (an ambit or CI pass of the same node, source, command and commit exists).
- `report`: `node_id`, `title`, `text` (markdown, up to 64 KB). Postable over HTTP (`POST /ledger/report`) and MCP.
- `promotion`: `ref` (the report), one path, `artifact` (`sha256:<hex>`). Written by `PromoteReport`: `POST /ledger/promote` `{record_id, path, overwrite?}` for a human, `promote_record` for an architect session.

## Requests, contract confirms (stage 32)

- `change_request`: `from`, `to` (nodes), `text`, `paths?`, `blocks_source?`. Stored under `to`.
- `request_status`: `ref`, `status` (`accepted`, `declined`, `done`), `reason` (required to decline), `commit?`. Open, then accepted or declined, then done; declined and done are final.
- `contract_confirm`: `node_id`, `commit`; `artifact` is the contract fingerprint, stamped by ambit.
- `POST /ledger/{change_request|request_status|contract_confirm}`; `ambit ledger post --kind ...`.
- Config `shared_paths`: globs any node may touch without a violation (`ambit config shared-path add`).

## Renames

A `rename` record maps the old id to the new one for records written before it, so a renamed node
keeps its findings, reviews and observations, and a node later created under the old id does not
inherit them. Records are never rewritten. Reading is cached by file path, size and modification time.
