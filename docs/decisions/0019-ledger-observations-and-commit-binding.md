# 0019: Ledger observations and commit binding

## Date
2026-12-23

## Summary
The ledger stores claims, observations and evidence, each with an actor, a commit (or range) and
a reference. Ambit never produces a verdict about code: it records what was observed and what
was claimed, and shows where they disagree. Commits are tied to nodes by an `Ambit-Node:`
trailer. This supersedes item 5 of ADR 0018 ("evidence is not tied to a commit yet") and its
follow-ups on commits and the read cost.

## Decision
1. **Schema 2, additive.** Records gain `actor`, `role`, `milestone`, `commit_range`, `dirty`,
   `diff_hash` and `artifact`. Schema 1 files and unknown fields keep reading. `actor` and `role`
   are labels, not an access check; the ledger remains evidence, not a security boundary.
2. **New kinds.** `observation` (a mechanical fact: `source` verify, scope, deliverables, drift,
   edge or repo; `state` pass, fail, not_configured or not_runnable, with a reason),
   `claim` (an agent's self-report), `merge` (a node's work merged at a commit, linking the
   repo observations taken there), `amendment` (a model change that cites a decision or finding),
   `acknowledge` (a reader saw a stale or discrepant record and accepts it, with a note) and
   `rename` (an old node id mapped to the new one). `acknowledge` and `amendment` are stored now
   and read by the readiness stage.
3. **Observations replace verify_run and edge_proof as writers.** `run_verify` and
   `check_dependents` write observations (`source` verify and edge). The done gate and summaries
   read old and new evidence alike through one mapping. A timeout is `fail` with reason
   `timeout`. A check that examined nothing is `not_configured`, never a pass.
4. **Commits are validated, observations are stamped.** A posted commit must exist in the
   repository (abbreviations are stored in full). Observations ambit makes record HEAD, a `dirty`
   flag and a short hash of the uncommitted changes (never refused), and the node's commit range.
5. **Attribution by trailer.** The prepare-commit-msg hook adds `Ambit-Node` (from `AMBIT_NODE`,
   else the checkout's assignment), `Ambit-Actor` (`AMBIT_ACTOR`) and `Ambit-Milestone`
   (`AMBIT_MILESTONE`). An existing trailer is never replaced and the hook never blocks a commit.
   A node's commits are those carrying its trailer since the merge-base with trunk; commits
   without a trailer that only touch the node's scope are listed apart as unattributed, never
   counted. Shared-file touches are reported, not violations.
6. **`requires` and an environment fingerprint.** A node lists the tools and environment variable
   names its verify commands need (names only, never values). A run that lacks any is
   `not_runnable` with the reason and starts nothing. Every verify observation carries OS,
   architecture, ambit version, tool version lines and which required variables were set.
7. **Renames keep the evidence.** A `rename` record maps the old id to the new one for records
   written before it; records are never rewritten, and a node later created under the old id does
   not inherit them.
8. **Merge.** A `merge` record names the merge commit and links `repo` observations from the
   `repo_verify` commands in config.json, run at that commit. With none configured the observation
   is recorded `not_configured`, so a merge never looks verified when nothing ran.
9. **Stamps are taken before the run.** A verify run or repo run records the commit, dirty flag and diff hash of the checkout as it was when it started, and says so when the checkout changed while it ran. `diff_hash` covers the diff and the contents of untracked files; a git failure counts as dirty (`unknown`), never clean. Trailers are matched through rename aliases, and attribution reads the branch with one `git log`.
10. **Read cost.** Parsed record files are cached by path, size and modification time.

## Rationale
- A real multi-agent run found that checks produced no serious findings while fresh-context
  reviewers produced all of them. Ambit should record that evidence, not stand in for it.
- A claim that no observation backs up is only visible if both are stored with the same commit.
- Attribution by branch name or file glob misattributes work on integration branches; a trailer
  travels with the commit.

## Impact
- New `observation`, `claim`, `merge`, `amendment`, `acknowledge` and `rename` records under
  `.arch/ledger/`; `ambit ledger post|observe`, `ambit attribution`, `ambit trailer`.
- `ambit hook install` also writes prepare-commit-msg.
- `get_ledger` and `get_node_round` carry an `attribution` field.
- New node field `requires`, new lint rule `verify-requires` (advisory), new config keys `trunk`
  and `repo_verify`.
- The done gate is unchanged in this stage. `check_done` is removed in the readiness stage (see "Stage 29: readiness" below).

## Stage 29: readiness

- `check_done` is removed. It gave one verdict computed live and recorded nothing. Its jobs moved:
  scope, deliverables and drift are observations (`ambit ledger observe`), verify is `run_verify`,
  the completion advice is `may_set` in readiness, the contract-changed warning is a readiness
  warning, and attribution is `Ambit-Node` trailers.
- `get_readiness` (MCP), `GET /api/nodes/{id}/readiness` and `ambit readiness` read the ledger
  and the checkout and return evidence lines with no overall verdict and no `pass` field. A line
  nobody recorded is `missing`; `unmet` lists the facts that need a reader's attention.
- **Staleness** is the change of files in the node's scope (the milestone's own globs for
  milestone lines) between the line's commit and the checkout, whitespace-insensitive
  (`git diff -w --ignore-blank-lines`), with untracked files counted. It is a warning: the done
  gate does not read it. A schema-1 record has no commit and is shown as `unbound`.
- **Acknowledge** is a ledger record naming the observation, a reason and the commit and tree it
  was made at. It hides a staleness warning until the scope changes again. It does not hide a
  failure or a missing line.
- Milestones may carry `scope` globs; evidence and commits are attributed per milestone through
  `Ambit-Milestone`. Milestone status stays set by people; ambit does not derive it. A new
  advisory lint rule, `milestone-scope`, flags a milestone glob the node's scope does not cover.
- Agents record scope, deliverables and drift observations with the CLI for now; MCP write tools
  come with stage 31.

## Stage 30
See ADR 0020 (release policy and inbox): `releases_on`, session actor labels, the architect done
policy, `needs_owner` and the server-side inbox.

## Follow-ups
- [x] Readiness projection that reads observations, staleness and acknowledgements (stage 29).
- [ ] `ambit ledger post --kind acknowledge --worktree X` stamps the main checkout, not the worktree; pass `--commit` for now (review of stage 29, S5).
- [ ] Add the project stage gate to readiness `may_set`; `-w` staleness hides re-indentation in Python or YAML.
- [ ] MCP write tools for claims and observations for subagents (stage 31).
- [ ] SSE event for ledger changes; cap or archive old observations.
- [ ] Resolve node_modules/.bin tools when probing versions for the fingerprint (they record `unknown`).
- [ ] A commit stamped with an old node id between its rename and a node being recreated under that id is attributed to the recreated node: there is no record of when it was recreated.
- [ ] Record the real identity behind `by` when ambit supports more than one user (ADR 0018).

## References
- [`docs/contracts/ledger.md`](../contracts/ledger.md), ADR 0018, `docs/planning/stages/28-record-model/`
