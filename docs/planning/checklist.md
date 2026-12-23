# v1 Checklist

## Status

Live rollup. The working lists are the stage `tasks.md` files. When a box changes here,
change it there in the same edit. Slice logs record what a finished pass shipped; they do
not replace these boxes.

## Date

2026-09-27

## How to use this

Work the stages in order. A stage is done when every task in it is checked and, where the
stage has a release gate, that gate's test passes. Task 06.7 is the exception: brief
iteration continues after the other stage 06 tasks and does not hold the equivalence gate.
Gates are also listed on their own below so they can be read without scanning the whole list.

## Release gates

These six stop a stage being declared done early. Detail is in
[`v1-build-plan.md`](v1-build-plan.md).

- [x] **01.9** `.gitignore` integration test — real `ambit init`, real `git init`, real
  `git add -A`, and `local.json`, `.arch/.cache/`, `.arch/.proposals/` absent from
  `git status --porcelain`.
- [x] **02.8** Enforcement unit coverage — glob matching, `protected`, unmapped-file rules.
- [x] **04.8** Proposal apply atomicity and staleness hash comparison.
- [x] **05.6** Relationship interior level — duplicate edges, members scoped to the edge.
- [x] **06.6** `check_scope` and `ambit check` return the same verdict for the same inputs.
- [x] **08.5** npx shim checksum verification. The shim does not ship without it.

## Stage 00 — Foundation

Done. [Stage](stages/00-foundation/README.md).

- [x] **00.1** Project root is the only git repository; `frontend/` is a subdirectory.
- [x] **00.2** Root `.gitignore` covers Node, Go, and the ambit working paths.
- [x] **00.3** Go module `github.com/KoJaco/ambit` with stub packages, and `make test` /
  `make build` succeed.

## Stage 01 — Canonical model

[Stage](stages/01-canonical-model/README.md).

- [x] **01.1** Read and write a node pair, preserving unknown fields.
- [x] **01.2** Read and write `index.json`, `config.json`, and gitignored `local.json`.
- [x] **01.3** Build the in-memory index: hierarchy by `parent_id`, relationships apart.
- [x] **01.4** Mutations: create, update, delete, set relationship, set scope and protected.
- [x] **01.5** Derive immutable slugs, with a numeric suffix on collision.
- [x] **01.6** Report orphans, dangling references, and hand-edited cycles on load.
- [x] **01.7** Rebuild the index when watched model files change.
- [x] **01.8** `ambit init` scaffolds `.arch/` and appends ignore entries idempotently.
- [x] **01.9** Release gate: the `.gitignore` integration test passes.

## Stage 02 — Enforcement

[Stage](stages/02-enforcement/README.md).

- [x] **02.1** `CheckScope` in `ambit-core`, one function for the CLI and later MCP.
- [x] **02.2** Map `git diff --name-only` onto nodes through `implementation` globs.
- [x] **02.3** Read the active assignment from `local.json`.
- [x] **02.4** Reports name the node and the rule hit. Exit code 0.
- [x] **02.5** `git check-ignore` warning, shared for `ambit check` and later `ambit start`.
- [x] **02.6** `ambit check` subcommand.
- [x] **02.7** `ambit hook install` refuses to clobber an existing `pre-commit` hook.
- [x] **02.8** Release gate: unit coverage for globs, `protected`, and unmapped files.

## Stage 03 — Architect canvas

[Stage](stages/03-architect-canvas/README.md).

- [x] **03.1** `ambit start` binds to localhost and refuses other interfaces.
- [x] **03.2** Drill-down query and endpoint return one level.
- [x] **03.3** Single-node read, including prose, for the inspector.
- [x] **03.4** Integrity warnings ride along with reads and have their own fetch.
- [x] **03.5** Direct graph mutations over HTTP, through `ambit-core`.
- [x] **03.6** Assignment write into `local.json`, and the contract line that names it.
- [x] **03.7** Layout cache storage in core, and get/put endpoints that never touch canonical files.
- [x] **03.8** SSE for model-changed and integrity-changed.
- [x] **03.9** `ambit start` runs the ignore check before serving.
- [x] **03.10** Delete the pipeline domain and the abandoned canvas skeleton.
- [x] **03.11** Routes `/` and `/node/:nodeId`, on `@xyflow/react` v12.
- [x] **03.12** Canvas renders one fetched level, with labelled relationships.
- [x] **03.13** Inspector for ambit fields, including empty-scope and protected copy.
- [x] **03.14** Sidebar becomes hierarchy navigation and node creation.
- [x] **03.15** Typed API client and SSE client.
- [x] **03.16** elkjs per level, recompute only on structural change, drag writes the cache.
- [x] **03.17** Vitest on layout-cache keying and the inspector's scope preview.
- [x] **03.18** Remove confirmed-dead template leftovers and replace the frontend README.

## Stage 04 — Review gate

[Stage](stages/04-review-gate/README.md).

- [x] **04.1** Read and write a proposal directory: manifest plus materialised node files.
- [x] **04.2** Stage a proposal from core, callable by tests before MCP exists.
- [x] **04.3** Compute staleness at read time from `base_hash`.
- [x] **04.4** Accept and reject per operation; accept is atomic; accept-all skips stale.
- [x] **04.5** Remove a proposal once every operation is resolved.
- [x] **04.6** Proposal HTTP endpoints, including the stale-confirm `409`.
- [x] **04.7** SSE event `proposals-changed`.
- [x] **04.8** Release gate: apply atomicity and staleness hash comparison.
- [x] **04.9** Review UI: per-node accept and reject, stale state visually distinct.
- [x] **04.10** Vitest on proposal diffing.

## Stage 05 — Relationship drill

[Stage](stages/05-relationship-drill/README.md).

- [x] **05.1** Stable relationship ids; multiple edges between the same pair.
- [x] **05.2** Interior level query; members not on endpoint parent levels.
- [x] **05.3** Proposals stage and accept relationship interiors atomically.
- [x] **05.4** HTTP relationship level, client route, layout cache key, SSE.
- [x] **05.5** Canvas drill on labels with an interior.
- [x] **05.6** Release gate: interior level and duplicate-edge test.
- [x] **05.7** Connection points and edge-side drag (layout cache only).
- [x] **05.8** Review operation detail visual clarity pass.

## Stage 06 — Agent interface

[Stage](stages/06-agent-interface/README.md).

- [x] **06.1** `ambit mcp` over stdio, independent of `ambit start`.
- [x] **06.2** Five authoring tools, each staging a proposal and saying it was not applied.
- [x] **06.3** `get_context` returns an imperative brief with the required framing.
- [x] **06.4** `check_scope` calls the stage 02 function against a caller-supplied file list.
- [x] **06.5** `update_node_status` writes the status field directly.
- [x] **06.6** Release gate: `check_scope` and `ambit check` agree.
- [ ] **06.7** Iterate the brief against Codex, Cursor, and Claude Code, and record what changed.

## Stage 07 — Node presentation

[Stage](stages/07-node-presentation/README.md). Planned after stage 06; see
[product-iteration-notes.md](product-iteration-notes.md).

- [x] **07.1** Closed icon registry; optional `icon` on nodes; MCP docs list allowed ids.
- [x] **07.2** Closed shape registry; `standard` default; optional `shape`; suggested pairings in docs only.
- [x] **07.3** Default node colour from `type`; free-form types get a neutral default.
- [x] **07.4** Inspector colour (and shape) picker; optional canonical fields.
- [x] **07.5** MCP optional `icon` / `shape` on create/update; colour architect-first unless opened.
- [x] **07.6** Contract/docs slice and slice log.
- [x] **07.7** Drill affordance: level summaries expose has-children; NodeCard shows hint.
- [x] **07.8** ~~Lift/embed~~ superseded by 07.9-07.11 (decision 0010).
- [x] **07.9** Core anchor roll-up: `Level(parent, expanded)`, aggregated edges, `expand` param, config thresholds.
- [x] **07.10** Group/summary rendering, compound ELK layout, view mode in layout cache.
- [x] **07.11** Group/ungroup as reviewed proposals; shallow-model agent guidance.

## Stage 08 — Distribution

[Stage](stages/08-distribution/README.md).

- [x] **08.1** `react-router build` produces the client bundle the Go build embeds.
- [x] **08.2** `ambit start` serves the embedded SPA.
- [x] **08.3** Unmatched non-API paths fall back to the SPA entry document.
- [x] **08.4** `npx @kojaco/ambit` detects the platform, downloads the binary, and caches it.
- [x] **08.5** Release gate: the shim verifies a checksum before it runs a downloaded binary.

## Stage 22: honest checks

- [x] **22.1** Tri-state `state` on check_done, run_verify, check_dependents, check_deliverables.
- [x] **22.2** check_done evidence level and opt-in `run_verify`.
- [x] **22.3** Committed work on trunk is not_configured.
- [x] **22.4** Zero declared deliverables is never pass.
- [x] **22.5** `verify-runnable` lint rule.
- [x] **22.6** `startable` and `in_flight` on the build order.
- [x] **22.7** Worktree deny-rule runbook note.

## Stage 23: evidence ledger

- [x] **23.1** Ledger store and schemas.
- [x] **23.2** Completion gate with recorded human override.
- [x] **23.3** MCP record and read tools; verify runs auto-recorded.
- [x] **23.4** HTTP routes.
- [x] **23.5** Brief lists open findings and decisions.

## Stage 24: human inbox

- [x] **24.1** Ids beside names (cards, sidebar, run plan) and a sidebar filter on id or name.
- [x] **24.2** Inbox sheet with "blocking N nodes" (`blocks_count` on the build order).
- [x] **24.3** Actions in place: resolve or waive finding, answer decision, clear gate, mark done with override reason, bulk mark ready nodes done.
- [x] **24.4** Evidence section in the node inspector.
- [ ] **24.5** Auto-accept rules for ledger-driven spec syncs (moves to stage 25 with sync debt).

## Stage 25: sync debt, edges, CI

- [x] **25.1** Text out of date with the design (`text_sync`, `text-stale` lint, brief, inbox).
- [x] **25.2** Edge proofs from `check_dependents`.
- [x] **25.3** Change notes and shared-manifest guidance in `check_done`.
- [x] **25.4** `ambit ledger post|list` and CI runbook.
- [x] **25.5** `get_node_round`.
- [ ] **25.6** Second-project validation (needs a person).

## Explicitly not v1

From [`spec-v1.md`](spec-v1.md) Section 12. These stay unchecked on purpose. Building one
requires an ADR or a spec change, not a quiet task.

- [ ] Codebase scanner
- [ ] Governance beyond `protected` and `scope`
- [ ] Human-escalation UI
- [ ] Multi-agent orchestration
- [ ] CI enforcement
- [ ] Cloud sync, accounts, multiplayer, billing
- [ ] Freeform natural-language-to-architecture generation
- [ ] An LLM client inside ambit
- [ ] A node type registry
- [ ] SQLite or any database
- [ ] Component and end-to-end frontend tests
- [ ] `--strict` / blocking `ambit check` by default

## References

- Ordering: [`v1-build-plan.md`](v1-build-plan.md)
- Stages: [`stages/`](stages/)
- Unresolved: [`open-questions.md`](open-questions.md)

## Stage 29: readiness
- [x] **29.1** Staleness by scope diff, acknowledgements, `latestObservation`.
- [x] **29.2** `get_readiness` (MCP, HTTP, CLI) and `CompletionAdvice`.
- [x] **29.3** Remove `check_done`; rewrite briefs, next steps, tool descriptions, docs.
- [x] **29.4** Milestone `scope`, per-milestone readiness, `milestone-scope` lint.
- [x] **29.5** Node panel: evidence lines, stale and acknowledged badges, Acknowledge.

## Stage 30: inbox, release policy, architect done
- [x] **30.1** `releases_on` field, effective rule, merge-record release in build order and brief, readiness release block.
- [x] **30.2** `needs_owner` finding status.
- [x] **30.3** Server inbox: core, `GET /inbox`, `list_inbox`.
- [x] **30.4** Session actor and role, `done_policy`, `UpdateStatusAs`, `ambit config done-policy`.
- [x] **30.5** UI: server inbox, owner and proposal rows, node search, ids, `releases_on` control, badges.

## Stage 31: scoped sessions, agent evidence, reports
- [x] **31.1** `origin` on observations; `report` and `promotion` kinds; `PromoteReport`; self-reported evidence needs corroboration for architect done.
- [x] **31.2** `ambit mcp --node`, scoped tool set and node guards; `record_claim`, `record_observation`, `record_report`, `promote_record`.
- [x] **31.3** `ambit mcp-config`, brief export tools section, `POST /ledger/promote`, inbox `report` row.
- [x] **31.4** UI: self-reported badge, Reports with Promote, inbox report row.

## Stage 32: change requests, shared files, contract state
- [x] **32.1** `change_request` / `request_status`, readiness line, brief, build order, inbox, MCP tools.
- [x] **32.2** `shared_paths`, `ambit config shared-path add`, `shared` scope kind, drift ownership.
- [x] **32.3** `contract_confirm`, derived contract state, `confirm_contract`.
- [x] **32.4** `caused_by` on proposals, amendment records on accept.
- [x] **32.5** UI: requests, contract line, shared files, cause chip.
