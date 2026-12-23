# Contract: MCP Tool Surface

## Purpose

Defines the tools ambit exposes over MCP, and the semantics a coding harness can rely on.
This is the boundary between ambit and every agent that touches the model — Codex, Cursor,
Claude Code, or anything else speaking MCP.

Two distinct consumers use this surface for different things, and the split matters:

- **The architect's harness**, used to author the model from a transcript or to flesh out a
  node. Calls the staged authoring tools.
- **An assigned coding agent**, building the thing a node describes. Calls `get_context`,
  `check_scope`, and `update_node_status`.

## Scope

**In scope:** all seventeen tools, their arguments, return shapes, staging behaviour, and the
framing requirements for `get_context`.

**Out of scope:** the MCP protocol itself, the proposal file format (see
[`proposals.md`](proposals.md)), and the model file format (see
[`arch-model-format.md`](arch-model-format.md)).

## Versioning

- **Current version:** v1
- **Compatibility:** Additive. New tools and new optional arguments may be added; existing
  tool names, required arguments, and staging behaviour may not change meaning.
- **Change policy:** Moving a tool between staged and direct is a breaking change to the
  product's safety posture and requires an ADR, not a version bump.

## Definitions

- **Staged** — the tool's effect is written to `.arch/.proposals/`, not to the canonical
  model. It takes effect only when the architect accepts it in the UI.
- **Direct** — the tool writes to the canonical model immediately.
- **Assignment** — the node currently assigned to an agent, recorded in the gitignored
  `local.json`. Determines whose `scope` applies during `ambit check`.
- **Brief** — the formatted, imperative task description `get_context` returns. Not a data
  dump.

## Contract Shape (Conceptual)

Transport is **stdio**, invoked as `ambit mcp`. This matches how Codex, Cursor, and Claude
Code expect to launch a local MCP server: a direct command, not a running HTTP server.

The process is **independent of `ambit start`**. MCP works whether or not the UI server is
running. See [ADR-0003](../adr/0003-runtime-and-distribution.md).

All twenty-six tools are thin wrappers over `ambit-core`, sharing the identical validation and
write path as the HTTP API. There is never a second implementation of what a valid mutation
is.

---

### Authoring tools (staged)

All of the authoring tools write to `.arch/.proposals/<proposal-id>/` and return the proposal ID. **None of
them modify the canonical model.** Every one of them must say so in its returned message, so
an agent does not report to its user that a change has been made when it has only been
proposed.

**Graph modeling.** Authoring harnesses should follow the **Modeling guidance** section in
[`arch-model-format.md`](arch-model-format.md) (hierarchy vs relationships, reachability,
external actors, entry→module patterns). That guidance is **not** injected into
`get_context` for implementation agents — see
[decision 0008](../decisions/0008-arch-graph-modeling-guidance.md). MCP tool descriptions
for `seed_model`, `create_node`, `update_node`, and `set_relationship` summarise the same rules
and end with one shared line: *"Prefer shallow models. Use a container node to group related
nodes. Nest more than three levels only for genuinely separate subsystems."* (decision 0010;
`core.ShallowModelGuidance`). The `get_context` brief carries the same line as a single closing
sentence, the one exception to the "no graph doctrine in the brief" rule. The tool surface is
unchanged: group and ungroup are canvas operations that stage ordinary create/update/delete
proposals.

#### `seed_model(transcript, parent_id?, nodes?, relationships?, updates?, delete_relationships?, delete_nodes?)`

Propose a model from a client transcript. The headline authoring tool: the architect pastes
or points their harness at a transcript, and the harness produces a set of nodes and
relationships. ambit does not call a model provider; the harness supplies the graph.

- `transcript` — the transcript text. Required.
- `parent_id` — optional. When present, proposed nodes without their own `parent_id` or
  `relationship_id` become children of that node.
- `nodes` — array of node payloads (`name`, `type`, optional `id`, `parent_id`,
  `relationship_id`, `implementation`, `scope`, `protected`, `spec`, `icon`, `depends_on`,
  `contract`). An optional
  `id` is a caller-chosen slug (see `create_node`); other nodes and `relationships` in the
  same call may reference it.
- `relationships` — optional array of edges (`from`, `to`, optional `label`, `kind`,
  `contract`, optional `relationship_id` when updating an existing edge).
- `updates` — optional array of `update_node` payloads (same fields and rules as
  `update_node`).
- `delete_relationships` — optional array of relationship ids to delete.
- `delete_nodes` — optional array of node ids to delete (leaf nodes only, as `delete_node`).

At least one of `nodes`, `updates`, `delete_relationships`, `delete_nodes` is required.
Operations are staged in the order creates, updates, relationships, relationship deletes,
node deletes, so a restructure (reparent children, then delete the old container) is one
proposal. Accept-all on a proposal is all-or-nothing for failures (see
[`proposals.md`](proposals.md)).

Returns the proposal ID and a summary of what was proposed — node count, names.

When proposing `relationships`, use them for runtime or logical flow at a level, not for
containment (use `parent_id` on nodes). Mirror patterns in the reference `.arch` graph
(`canvas-data-flow`, `agent-interface-data-flow` under `platform`).

This tool exists **only** for transcript-seeded generation. Freeform
natural-language-to-architecture is explicitly out of scope for v1; see
[`docs/planning/spec-v1.md`](../planning/spec-v1.md) Section 12.

#### `create_node(name, type, id?, parent_id?, relationship_id?, implementation?, scope?, protected?, spec?, icon?, depends_on?, contract?)`

Propose one new node. `spec` is the markdown prose that becomes the node's sibling `.md`.
Optional `icon` must be an id from the closed registry in
[`arch-model-format.md`](arch-model-format.md). Colour, canvas `renderer`, and `schema` rows are architect-only (HTTP inspector).
The node's `id` is derived from `name` by `ambit-core` unless the caller supplies `id`: a
lowercase slug (letters, digits, single hyphens). A supplied `id` is rejected when it is not a
slug, when a node already has it, or when a pending proposal reserves it, so agents can name
a node and reference it later in `parent_id` or edges. Optional `relationship_id` attaches the node to a relationship interior (mutually
exclusive with `parent_id`).

Optional build-planning fields (all bounded, defined in [`arch-model-format.md`](arch-model-format.md)):
`external` (bool), `human_gates` (`[{kind, note?}]`, kind `decision|credential|phone|deploy_approval|install`),
`deliverables` and `references` (repo-relative paths), `shared` (bool), `milestones`
(`[{id, label?, status?}]`) and `gates` (ids of nodes that wait for this one). They are accepted
by `create_node`, `update_node` (omitted means unchanged, `[]` clears a list, `false` clears a
bool) and each `seed_model` node or update. A `gates` id must exist and must not create a
dependency cycle.

Optional `depends_on` is an array of node ids that must be built first. Set it only for real
build ordering, never to mirror flow direction (relationships express flow). Ids must exist (or
be created earlier in the same proposal); a cycle is rejected. Optional `contract` is
`{payloads?: string, invariants?: string[], errors?: string[], owns_data?: string[]}`: put
interfaces here rather than in `spec` prose. Limits and validation are in
[`arch-model-format.md`](arch-model-format.md); violations are rejected at proposal time.

#### `update_node(node_id, ...fields)`

Propose changes to an existing node. Any subset of mutable fields: `name`, `type`,
`parent_id`, `relationship_id`, `implementation`, `scope`, `protected`, `spec`, `icon`,
`depends_on`, `contract`. Registry ids are documented in [`arch-model-format.md`](arch-model-format.md). `color`,
`renderer`, and `schema` are not settable via MCP.

`depends_on` and `contract` are pointers in effect: omitted means unchanged, a present value
replaces, and `[]` / `{}` clears. `status` is not settable here (the error names
`update_node_status`); an `id` field is refused with an error that names `new_id` and
`rename_node`; a `relationship_id` that does not exist is refused with an error that names
`set_relationship`. Every staged operation is still cycle-checked on its own as it is
staged. Within a contiguous run of `update_node` operations, those that move a node
(`parent_id`) are ordered first, so a move plus a `depends_on` change in one proposal works
whichever order they are written in. A set of changes that is only valid when applied in one
particular order (for example swapping two nodes' parents or dependencies) can fail the
per-operation checks; split it into separate proposals, each valid on its own.

`new_id` renames the node: it stages an `update_node` for the other fields in the call (when
there are any) followed by a `rename_node`, as in `rename_node` below.

#### `rename_node(node_id, new_id)`

Propose changing a node id. Accepting rewrites the id in the node file names (`.json` and
`.md`), `parent_id` and `depends_on` of other nodes, relationship endpoints, the active
assignment (`local.json`), cached layouts (the node's own level moves to the new key; hashed
variants are dropped; edge attachments of a layout that held the node are dropped) and the
spec file. `implementation` globs and prose are left unchanged. Rejected at staging with
`ErrExists` when `new_id` is taken, is a relationship id, or is reserved by a pending
`create_node` or `rename_node` of another proposal; `ErrBadOperation` when it is not a slug (max 64 characters) or
equals the current id. Inside one proposal every other operation refers to the node by its
**current** id: renames are ordered last. Other pending proposals that name the old id go
stale (node missing). A failed accept restores every touched file.

#### `withdraw_proposal(proposal_id)`

Withdraw a pending proposal. Only the MCP session that staged it may do so (each session has
a random origin id stored in the manifest, never shown in the UI); proposals staged from the
UI or by another session are refused with `ErrBadOperation`. The proposal stays queryable as
`withdrawn`. The architect can always delete any proposal in the UI.

#### Proposal fields on every staging tool

`seed_model`, `create_node`, `update_node`, `rename_node`, `delete_node`, `set_relationship`,
`delete_relationship` and `set_constraints` also accept:

- `change_set` (slug, max 64): groups related proposals. Stored in the manifest and returned
  as `change_set` by `list_proposals`, `GET /proposals`, `GET /proposals/{id}`, `get_proposal`
  and the proposal state. Display and accept/reject grouping in the UI is backend-ready; the
  UI does not group yet.
- `supersedes` (proposal id): a pending proposal staged by the same session (same origin;
  the staging tools may differ). After the new proposal stages successfully the old one is
  withdrawn, and its pending `create_node` ids are free for the new one to reuse. A failed
  staging leaves the old proposal in place.
- `depends_on_proposal` (proposal id): the new proposal is validated against the model as it
  will be once that pending proposal is accepted (its creates, updates, deletes, renames and
  edges are visible; base hashes match its staged files). It is stored as
  `depends_on_proposal` and accepting any of its operations is refused (`ErrStale`) while the
  named proposal is still pending, and also when it was withdrawn, superseded or fully
  rejected (re-stage against the current model). Not modelled for the predecessor:
  `delete_relationship`, `set_constraints` and multi-level chains (a predecessor that itself
  depends on another pending proposal). It cannot equal `supersedes`.

#### `delete_node(node_id)`

Propose deleting a node. Deleting a node with children is rejected at proposal time rather
than at apply time, so the agent gets the error while it still has context, instead of the
architect discovering it at review.

#### `delete_relationship(relationship_id)`

Propose deleting one edge. Rejected at proposal time when the edge does not exist. Goes stale
if the edge's `from` node is edited before review. Applying it also removes any nodes inside
the edge (relationship interior); the endpoint nodes are kept.

#### `set_relationship(from, to, label?, kind?, relationship_id?, contract?)`

Propose creating or modifying a cross-cutting relationship. Directed. `kind` is one of
`sync`, `async`, `data`. Omit `relationship_id` to upsert: an existing edge (on disk or
earlier in the same proposal) with the same `from`, `to` and `label` is updated in place
(an omitted `kind` keeps its kind), otherwise a new edge is created, so seeding the same
edge twice yields one edge; note that distinct unlabelled `A -> B` edges therefore merge
into one. Provide `relationship_id` to update an existing edge, including changing its
`from`/`to` endpoints (staged path only; the direct HTTP `PUT /relationships` never moves
endpoints). `seed_model` relationships accept `relationship_id` too.

Optional `contract` is `{format?: "openapi"|"jsonschema"|"text", ref?: string, text?: string}`:
what is on the wire, stored as opaque text. Omitted leaves an existing edge's contract
unchanged; `{}` clears it. The op goes stale if the edge's own JSON (including its contract)
changed since staging.

Do not add relationships merely to connect every sibling; add them where the architect needs
to see control or data flow. Endpoints must reference existing node ids.

---

### Read and report tools (direct)

Authoring guidance carried in tool descriptions and the `get_context` brief: model high-level
first; containers are deployment zones; nest about three levels; ask the user how they want the
top-level view before drilling down; add no edge that carries no information; set explicit ids
on created nodes; call `list_icons` before choosing icons.

#### `get_context(node_id)`

Returns the assigned agent's task brief. **This is the most important tool in the surface**,
and the one whose output quality determines how often the enforcement backstop has to fire.

It returns a formatted, imperative brief — not a serialised node. A raw data dump would make
the agent infer its constraints, and inference is exactly what should not be happening here.

**Required framing.** The brief must:

- **Enumerate the allowed paths explicitly**, from the node's `scope` (defaulting to
  `implementation` when empty). List the globs; do not describe them in prose.
- **Name protected paths and sibling nodes as off-limits explicitly.** Do not merely omit
  them. An agent that has not been told a path is forbidden will treat it as unmentioned
  rather than prohibited, and unmentioned reads as permissible.
- **Include sibling nodes' interfaces without their implementation detail.** The agent needs
  enough to call into a neighbouring system correctly, and nothing that invites it to reach
  inside one.
- **Be imperative about the boundary and the escape hatch.** The agent may modify only files
  matching the given globs; if the task appears to require more, it must stop and report
  back rather than push through. The escape hatch has to be stated, or a capable agent will
  reason its way past the constraint to complete the task.
- **Instruct the agent to call `check_scope`** periodically during the task and before
  finishing.

**Brief sections, in order** (decision 0012): scope, protected paths and siblings; **Project
rules** (the `config.json` constraints, `must` first, present whenever any exist);
**Interfaces you must honour** (only relationships that carry a contract, marked provider or
consumer; edges without one are omitted, an explicit refinement recorded in decision 0012;
no per-interface cut; only a very large safety bound of 60000 characters, decision 0014);
siblings show their full contract; **your node's contract** (never truncated); **Build order** (your
direct dependencies and dependents only, unmet dependencies, container-aware done rule); the
`check_scope` instruction; **verify commands**; **deliverables, references, milestones, human
gates (with cleared state) and the nodes you gate**, when the node declares them; the
**risk and review** line that links risk to how you finish (`risk: high` finishes at
`needs_review`); and a closing line to record evidence, read it with `get_readiness` and then `update_node_status` when done,
followed by the subagent guidance. `ambit brief export [--node id|--all] [--out dir] [--force]`
writes the same briefs to `.arch/briefs/<node>.md` (marked as generated; a file without the
marker is not overwritten unless `--force`; externals and pure containers are skipped by
`--all`).

**This framing needs real iteration against actual harnesses, not a one-shot template.**
Build step 9 budgets time for it. Treat the wording as a tuned artifact and record what was
learned when it changes.

#### `check_scope(node_id, files)`

Runs the same `CheckScope` logic `ambit check` applies to a git diff, against a caller-
supplied file list. Callable mid-task, before an agent has gone too far.

- `node_id` — the node whose scope applies.
- `files` — list of paths the agent has touched or intends to touch.

Returns, per file: allowed, or a violation naming the node and the rule hit (`protected`, or
outside `scope`). Protection keeps other nodes out of a protected node's files: the node
assigned to a protected node may edit that node's own files (the `protected` rule is skipped
when the protected owner is the assignee), but nothing else, and with no assignment protected
files stay off-limits.

**Protection is advisory for MCP callers.** `check_scope` takes `node_id` from the caller, so
an agent that names the protected node as its own gets the owner exemption: the answer is
guidance, not enforcement. Protection is authoritative only for `ambit check`, which uses the
assignment a human set (`ambit assign` or the UI), not a caller-supplied id.

This costs almost nothing to build — it is the same underlying function reached over MCP
instead of from a diff — and it converts end-of-task failure into mid-task correction for any
agent that uses it.

#### `set_constraints(constraints)`

Staged, replace-all. `constraints` is the full list of project rules, each
`{id, text, severity?}` (`id` a unique slug, `text` 1..300 characters, `severity` `must`
(default) or `should`; at most 24). Applying it rewrites `config.json` `constraints`. The
response says the change is proposed and NOT applied. The architect edits constraints
directly in the UI (`PUT /constraints`); agents never write them directly.

#### `get_build_order(scope_node_id?, compact?, ready_only?)`

Direct, read-only. Returns the advisory build order derived from `depends_on` and `gates`:

```
{scope?,
 order: [{id, name, status, done, wave, class, depends_on, blocked_by,
          contract_changed?, gates?, gated_by?, human_gates?: [{index, kind, note?, cleared}],
          releases_on, released?, released_by?}],
 waves: string[][], cycles: string[][], unordered: string[],
 externals: [{id, name, status, human_gates?}],
 ready_now: string[], max_parallel: number, parallel_set: string[]}
```

`releases_on` is the node's effective release policy: `merged` (a `merge` ledger record for the node
frees the nodes that depend on it) or `accepted` (only status `done` does). Unset, it is derived:
`accepted` for high risk, protected, human-gated or review-required nodes, `merged` otherwise; set the
node field `releases_on` to override (a change to it needs a human to accept the proposal). `released`
is true, with the merge record's id in `released_by`, when a merge record frees dependents although
the node is not done; its status is unchanged and `blocked_by`, `ready_now` and `blocks_count` treat
it as finished (it stays in `in_flight` while awaiting review, and is not offered as `startable`). Containers with children are not released by a merge record. A merge record releases for as long as the node is not done; reopening a node does not re-block dependents. A project that posts no merge records behaves as before.

Only buildable nodes (leaves, or containers with `implementation` globs) are ordered; `wave`
is 1-based and nodes in one wave can be built in parallel. `blocked_by` lists unmet
dependencies, including spikes that gate the node (`gates` makes each listed node depend on the
spike). Nodes flagged `external` are left out of `order` and `waves`, are listed in
`externals`, and never block anything.

`class` is `blocked` (an unfinished dependency, or status `blocked`), else `needs-human`
(at least one human gate is not cleared), else `agent-parallel`. Cleared gates are per user in
the gitignored `.arch/local.json` (`gates_cleared`, `"<nodeID>#<hash of kind and note>"`); only a person sets
them (`PUT /gates` in the UI, no MCP tool). `ready_now` lists ordered nodes that are not
blocked, not done and not external (so it includes `needs-human` nodes and nodes already
`in_progress` or `needs_review`). `startable` is the part of it an agent can start now
(`agent-parallel` and not in flight; `assigned` still counts) and `in_flight` the part already started or awaiting review. `parallel_set` is a greedy packing, in order, of the `agent-parallel` nodes in `ready_now` (not the
`needs-human` ones) into
nodes whose `implementation` globs do not overlap, using the same sample-path overlap test as
the `glob-overlap` lint; `max_parallel` is its size.

`compact: true` keeps `startable` and `in_flight` and reduces each item to `{id, class, wave, done?}` and `externals` to ids (about a
tenth of the size on a large model); `ready_now`, `max_parallel`, `parallel_set`, `waves`,
`cycles` and `unordered` stay. `ready_only: true` keeps only the items in `ready_now` and
returns no `waves`. Optional `scope_node_id` limits it to a subtree (unknown id is an error).
The tool has no fixed output schema because the compact shape differs. Advisory only: it never
blocks `update_node_status`. Call it before building.

#### `set_part(id, name?, include?, root_node_ids?, delete?)`

Stages one `set_part` proposal operation (or `delete_part` when `delete: true`, which needs
only `id`) for a partial-scope model ([decision 0016](../decisions/0016-partial-model-scope.md)).
Staged like every authoring tool: a human accepts it in the UI, and the accepted operation
rewrites `config.json` `parts`. The scope itself (`whole` or `partial`) is human-set. One part
operation per proposal; its base hash covers only the `scope` and `parts` keys, so an unrelated
config change does not make it stale. Auto-accept never covers it.

#### `accept_proposal(proposal_id)`

Registered **only** when the server was started with `ambit mcp --role architect`; the default
server has no such tool. Accepts a pending proposal under the project's auto-accept policy
([decision 0017](../decisions/0017-architect-auto-accept.md)):

- Refuses (tool error) unless `config.json` `proposal_policy.auto_accept` is true and the
  effective stage is `build`; config is re-read from disk on each call.
- Refuses a proposal staged by the same MCP session (every session has a random origin; a
  proposal staged from the UI has none and any architect session may accept it).
- Refuses a restaged proposal (one re-created by undo); a human must accept it.
- Classifies every pending operation from the staged node bodies, not from the declared
  `fields`: the changed fields are the diff between the node on disk and the staged body
  (unknown keys included), and only the fields below are allowed. Each staged body is hashed
  when classified and re-checked right before it is applied; a body that changed in between
  refuses the accept. Auto-eligible: `update_node` changing only `spec` and `contract`;
  `depends_on` changes that remove dependencies or add acyclic ones (never an external or
  protected node); `implementation` and `scope` additions of narrow globs (no `**`) that match
  one of the node's own `deliverables`, whose every existing repo file is a deliverable or
  already owned by the node, and that overlap no protected node's globs (judged by glob
  against glob and against the real files); `create_node` under an existing non-protected,
  non-external container with no external or protected dependencies, none of the sensitive
  fields set (`stage`, `risk`, `review`, `human_gates`, `shared`, `protected`, `verify`,
  `gates`, `external`), and implementation globs under the same rule as additions;
  `set_relationship` between existing nodes, not protected or external, with the same kind as
  an existing edge (a new edge may be `sync` or have no kind). Never auto-eligible: anything
  touching a protected node, new `external` nodes, the sensitive fields, deletes, renames,
  constraint and part changes, stale operations.
- The proposal is applied to a scratch copy first; it is blocked when it does not apply cleanly or
  adds an enforced lint finding the live model does not already have. The scratch copy holds
  only `.arch`, so repo-file lint rules (such as `shared-manifest`) list files from the real
  repo. Constraints are free text and are not machine-evaluated: `set_constraints` is always
  human.
- Returns `{accepted, proposal_id, ops: [{index, op, node, rule, auto, reason?, diff_summary}],
  blocking?: [...], applied?: [index], message}`. When any operation is blocking nothing is
  applied and `blocking` lists those operations with reasons. On success the existing accept-all
  path runs (snapshot and rollback) and one entry is appended to `.arch/.proposals/audit.jsonl`
  (`GET /proposals/audit`).

#### `get_graph(include_contracts?, part?)`

Reads the whole model compactly and directly (no staging): `nodes` (id, name, type, parent,
relationship_id, status, `depends_on` and `has_contract` when set; no specs), `relationships` (id, from, to,
label, kind, `has_contract` when the edge has one) and
`pending_proposals` (id, source, summary, operation count; a `set_constraints` proposal has an operation with an
empty `node_id`). With `include_contracts: true`, each node and relationship that has one also
carries its full `contract` body. Also `method` (`{id, name}`) and `stage` (`{id, name}`, or `null` for a
stage-less method). Call it before authoring so ids
are reused and duplicates avoided. `part` (a part id from `config.json`) limits the result to
that part's `root_node_ids`, everything below them and the edges between them; the response
repeats it as `part`. An unknown part is an error.

#### `get_started()`

No arguments. Returns `{method: {id, name}, stage: {id, name} | null, guidance, stages:
[{id, name}], next_steps: [string]}` for the active workflow method (ADR 0013). `guidance`
is the method's text, the same string served as the MCP server `instructions`. `next_steps`
are short pointers derived from the method's data (stage gates, lint severities, stages
and `check.include_drift`), not from built-in method ids, so a user method gets advice
matching what it declares. Read-only. The server
`instructions` are fixed when the session starts (the SDK reads them at `initialize`), so
after a method change `get_started` is the live source.

#### `check_model(include_drift?, all_rules?, verbose_globs?, part?)`

Lints the model against the active method's rules (same implementation as `ambit
check-model` and `GET /check-model`). Returns `{ok, method, stage?, findings[], counts:
{advisory, enforced, total}, drift?, drift_error?, method_warning?}`. `method_warning`
(string, omitted when none) is set when the method named in `config.json` did not load
(for example an invalid file in `.arch/methods/`) and the result was computed under
`freeform`, so its enforced rules were not checked. Each finding is `{rule, severity:
"advisory"|"enforced", node_id?, relationship_id?, message}`. `ok` is false only when an
enforced finding exists; it never blocks a mutation. `include_drift` defaults to the
method's `check.include_drift` when omitted; an explicit `false` turns drift off even when
the method enables it; `all_rules` runs every rule as advisory. In `drift`, `unmatched_globs`
is replaced by `unmatched_globs_count` unless `verbose_globs` is true (see `check_drift`).
Read-only.

#### `list_proposals()`

Returns the same proposal summaries as `GET /proposals` (id, source, summary, operations,
unreadable flag).

#### `list_icons()`

Returns `icons`: the closed icon registry as `{id, label}` rows, label being a one-line
description. Same list as `GET /icons`. Use these ids for the `icon` field.

#### `check_drift(node_id?, worktree?, verbose_globs?, part?)`

Compares model globs with the files git can see: tracked files plus untracked files that
are not gitignored (same implementation as `ambit drift`). Returns
`unowned_files` (files no node's `implementation` matches; `.arch/` and files matching the
built-in or `drift_ignore` globs are excluded), `unmatched_globs_count` (number of
`implementation`/`scope` globs matching no file; the list itself, `unmatched_globs`
`{node, field, glob}`, is only returned when `verbose_globs` is true, because a design-stage
model has no files yet and the list is long), `overlaps` (`{path, owners}` for
files owned by two or more nodes of which at least two are not in an ancestor/descendant
relationship) and `ignored_files` (count skipped by ignore globs). In a partial-scope project
(`config.json` `scope: "partial"`), unowned files are reported only when they match an `include`
glob of some part, and `outside_parts` counts the others; `part` restricts the unowned list to
one part's globs (`check_model` and the drift observation use the same drift). `node_id` limits the
report to that node's globs and overlaps (unowned files are not reported). `worktree` reads
files from another checkout of the same repository (a linked git worktree), so an agent
can verify its own branch; the model still comes from the server's `.arch`. A path from a
different repository is refused. When more than 25 files are unowned the report carries a
`hint` (and `check_model` drift output the same) to add globs to `drift_ignore` in
`.arch/config.json`; `ambit config drift-ignore add <glob>` does that from the CLI. Read-only.

#### `update_node_status(node_id, status)`

Sets a node's `status` to one of `draft`, `specified`, `assigned`, `in_progress`,
`needs_review`, `done`, `blocked`.

**Writes directly, bypassing staging.** This is a deliberate exception. Routing it through
review would mean an agent finishing work leaves a proposal sitting unreviewed, so `status`
stops reflecting reality until the architect returns. The risk staging guards against is an
agent restructuring the model; a single enumerated field that cannot restructure anything
does not carry that risk, and it is trivially revertable.

**Stage gate.** Before writing, it asks the core `StageGate`. When the active method refuses
that status in the current stage, the call fails with a tool error carrying the gate
message (core `ErrStageGate`). Under `design-first` in the `design` stage, `assigned`,
`in_progress`, `needs_review` and `done` are refused; `draft`, `specified` and `blocked` are allowed.
`freeform` and `map-existing` never gate. The human UI and HTTP status control are not
gated.

**Completion policy** (decision 0015). Setting `done` or `needs_review` also asks the method's
`completion` policy (core `ErrCompletionGate`, HTTP code `completion_gate`). With
`review_required` an agent may not set `done`; it sets `needs_review` and a human sets `done`.
With `agent_may_complete: false` an agent may set neither. Whatever the policy, an agent may
not set `done` on a node that still has milestones not `done`, or whose `risk` is `high`: it
sets `needs_review` (this is what `get_readiness` reports as `may_set.finish_status`). A node's own `review` field
(`required` or `none`) overrides `review_required` for that node. Built-in methods leave the
policy open (agents may complete); a project turns it on with `method_overrides.completion`
in `config.json` or in a user method. The human UI and HTTP status control are not gated.

**Session role and the done policy** (stage 30). The session's role is `architect` when started with
`--role architect` and `implementer` otherwise; its actor name is `AMBIT_ACTOR` or the role. Both
are labels, not authentication. An implementer session may not set `done` on a node whose effective
`releases_on` is `accepted`. With `done_policy.architect_may_mark_done` on (config.json, set with
`ambit config done-policy architect on|off`, off by default) an architect session may set `done`
on a node in `needs_review` when: no milestone is open, the ledger gate passes, the latest review is an
approve whose `actor` is set and differs from every `Ambit-Actor` that committed for the node, and
the evidence has no `fail` or `not_runnable` line and no `missing` verify, scope or edge line.
Stale evidence never blocks. If who committed cannot be told (no attributed commits, even through the merge record's range, or a commit without `Ambit-Actor`), the call is refused: install the hook with `AMBIT_ACTOR` set. The refusal lists what is missing.

> Changed in stage 22: `pass` on `check_deliverables`, `run_verify` and `check_dependents` is now
> false when nothing was checked (use `state`), and `get_build_order` gains `startable` and
> `in_flight`. (`check_done`, which these notes once covered, was removed in stage 29; see
> `get_readiness`.)

#### `get_readiness(node_id, worktree?, base?)`

What the ledger says about a node right now, as evidence lines with no overall verdict
(stage 29; it replaces `check_done`). Read-only: it runs nothing and records nothing. To create
evidence, commit first, then call `run_verify` or `check_dependents`, or run
`ambit ledger observe --source scope|deliverables|drift` (`check_deliverables` only reads and
records nothing); then read this again.

Result: `{node_id, head, attribution_range?, lines, unmet, done_blockers, may_set, milestones?,
warnings}`.

- `lines` has one entry per kind of evidence: `scope`, `deliverables` and `drift` (the latest
  observation of each), `verify` (one per verify command, `not_configured` when the node has
  none), `edge` (one per dependent that has verify commands), `review`, `findings` and
  `decisions` (what is open now), `text_sync`, and the latest `claim` and `merge` when there are
  any. Each line is `{kind, name?, state, record_id?, observed_at?, commit?, dirty?, by?,
  milestone?, reason?, detail?, unbound?, stale?, stale_reason?, acknowledged?}`. `state` is the
  recorded observation state (`pass`, `fail`, `not_configured`, `not_runnable`) or `missing`
  when nobody recorded it.
- **Staleness** is a warning, never a gate. A line is `stale` when a file it depends on changed
  after the line's `commit`: for most lines the node's scope (the milestone's own globs for
  milestone lines); for `scope` any file; for `deliverables` the scope plus the deliverable
  paths; for `drift` the scope plus the implementation globs. Changes counted are
  committed, uncommitted and untracked ones, ignoring whitespace-only and blank-line-only edits
  (`git diff -w`; this also hides re-indentation in whitespace-significant files such as Python
  or YAML); `stale_reason` names up to three paths. Evidence taken with uncommitted changes is
  fresh while HEAD and the tree are exactly as they were; commit first, then record evidence on
  the commit. When the age cannot be judged (the line has a commit but the node has no globs,
  git failed or a glob does not parse) the line says `age_unknown` with the reason; this is
  never shown as fresh. A line taken
  with uncommitted changes is also stale when the working tree differs now (`diff_hash`). A
  commit that is gone from history is stale. A line with no commit (a schema-1 `verify_run`)
  is `unbound`: its age is unknown. `acknowledged` shows an `acknowledge` record for the line;
  it hides `stale` only while the scope has not changed again since the commit and tree it was
  made at. A failed, missing or not-runnable line is never hidden by an acknowledgement.
- `unmet` lists, as sentences, the lines that are missing, failed, not runnable or stale and not
  acknowledged. It is a list of facts, not a verdict; ambit does not say the node is ready.
- `done_blockers` is why the ledger would refuse `done` now (open blocker findings, open
  decisions, a missing approving review, verify not passing: the strings `DoneBlockersFor`
  gives). Stale evidence never blocks. `update_node_status` can also refuse for milestones, risk,
  review policy and the project stage.
- `may_set` is the completion policy's advice (`finish_status`, `agent_may_complete`,
  `review_required`, `partial`, `reason`, `note`). It does not know the project stage.
- `milestones` lists, for each milestone of the node, its attributed commits (those whose
  `Ambit-Milestone` trailer names it, found with `Ambit-Node`), its `scope` globs and the latest
  evidence recorded for it (observations and claims carry `milestone`).
- `attribution_range` is the node's commit range from `Ambit-Node` trailers on this branch.
- Pass `base` (a git ref) when the branch started from an integration branch, and `worktree`
  for a git worktree. HTTP: `GET /api/nodes/{id}/readiness[?base=]`. CLI:
  `ambit readiness --node id [--base ref] [--worktree path] [--json]`.

#### `check_deliverables(node_id, worktree?)`

Direct, read-only. Reports, for each path in the node's `deliverables`, `ok`, `missing`,
`empty` (a zero-byte file, or a directory with no non-empty file) or `unsafe` (the path or a
symlink leaves the checkout; it is never read): `{node_id, pass, state, declared, items:[{path, status,
bytes}], problems}`. A node that declares none is `state: not_configured` with `pass: false`:
nothing was checked. Pass `worktree` for a git worktree of the repository.

#### `run_verify(node_id, worktree?, timeout_s?)`

Direct. Runs the node's `verify` commands, taken only from the model on disk (never from a
pending proposal), one at a time with `sh -c` in the checkout (the worktree when given). Each
command has its own timeout (`timeout_s`, default 120, maximum 600). The environment is minimal:
a fixed allowlist (`PATH` with `node_modules/.bin` prepended, `HOME`, `USER`, `LANG`, `TMPDIR`,
Go and XDG cache variables, `CI`, ...) plus the variables the command itself names. Returns
`{node_id, dir, pass, state, results:[{command, status, exit_code, duration_ms, reason?, output?,
output_truncated?}], passed, failed, timed_out, not_runnable, warnings}`. `status` is `passed`,
`failed`, `timeout` or `not_runnable`: the command is not started when a binary it runs is not
found (a best-effort scan of the shell text, shell builtins excepted) or when a referenced
`$VAR` or `${VAR}` is unset (a default such as `${VAR:-x}` or an assignment in the command
counts as set). `output` is the last 8 KiB of stdout and stderr together. A timed-out command's
process group is killed. `state` is `pass` only when at least one command ran and every
command passed, `fail` when any failed, timed out or was not runnable, and `not_configured`
when the node has no verify commands; `pass` is true only for `state: pass`.

Security: these are shell commands from the model, with the user's file access, and nothing
is sandboxed beyond the environment and the timeout. Accept `verify` commands in a proposal
only if you would run them yourself. The tool is deliberately not annotated read-only: the
commands can have side effects, so clients must not auto-approve it.

#### `check_dependents(node_id, worktree?, timeout_s?)`

Direct. Runs `run_verify` for each direct dependent of the node (nodes whose `depends_on` names
it, and nodes it `gates`), to see whether finishing this node broke them. At most 16 are run
per call, within 15 minutes in total; dependents without verify commands, any beyond the cap,
and any not run before the time budget ran out (which also makes `pass` false) are listed in
`skipped`.
`state` is `fail` when any dependent failed, `not_configured` (and `pass` false) when there are no
dependents or none had verify commands, `not_run` (and `pass` false) when a dependent with
verify commands was skipped (cap or time budget) and none failed, and `pass` only when at least
one ran, all that ran passed and none with verify commands was skipped.
Returns `{node_id, pass, state, dependents:[{node_id, report}], skipped:[{node_id, reason}],
warnings}`. Same environment, timeout and trust rules as `run_verify`.

#### Ledger tools

`record_review`, `record_finding`, `resolve_finding`, `record_decision`, `answer_decision`,
`record_change_note` (append-only, not read-only annotated, safe for subagents) and `get_ledger`
and `get_node_round` (read-only; the brief, ledger summary, done blockers, build state and `attribution` in one call; `get_ledger` takes an optional `worktree` with `node_id`). See [`ledger.md`](ledger.md). A finding the owner handed to an agent (`assignee: "agent"`) needs a `reason` when `resolve_finding` closes it. `resolve_finding` with `status: needs_owner` (and a `reason`) says the finding is not the agent's to close: it leaves the agent's list and shows in the owner's inbox with the reason, stays unresolved and still blocks done. Records written over MCP carry the session's `actor` and `role`. `update_node_status done` is refused while the ledger
holds a blocker, an unanswered decision, a missing approve review (review-required or high risk)
or missing passing verify evidence; the error lists the record ids. `run_verify` and
`check_dependents` append `verify_run` records.

#### Scoped sessions and evidence tools (stage 31)

`ambit mcp --node ID [--actor NAME]` (or `AMBIT_NODE`) confines a session to one node. It keeps
every read tool and registers only `record_claim`, `record_observation`, `record_report`,
`record_review`, `record_finding`, `resolve_finding`, `record_decision`, `record_change_note`,
`run_verify` and `update_node_status` (never `done`); each refuses another node's id, a finding on
another node, and `serves`/`affects` naming another node, and a node id left out defaults to the
session's node. Authoring, `set_constraints`, `set_part`, `check_dependents`, `accept_proposal`
and `promote_record` are not registered. The scope is a label, not authentication (ADR 0021).

- `record_claim(node_id?, text, paths?, commit?, milestone?)`: a self-report ambit checks against the checkout.
- `record_observation(node_id?, source, state, command?, reason?, commit, artifact?, milestone?)`: stamped `origin: agent`; shown as self-reported and counted by the architect done policy only when an ambit or CI observation agrees. `edge` is refused.
- `record_report(node_id?, title, text, milestone?)`: a markdown body up to 64 KB for the node.
- `promote_record(record_id, path)`: `--role architect`, unscoped only. Writes the report to a deliverable path of its node and appends a `promotion` record.

#### Requests and contract confirmation (stage 32)

- `file_change_request(from_node?, to_node, text, paths?, blocks_source?)`: ask another node for a change. A scoped session files only as its own node. Advisory unless `blocks_source`.
- `resolve_change_request(request_id, status, reason?, commit?)`: `accepted` or `declined` (reason required) by an architect session; `done` by the node asked or an architect. Declined and done are final.
- `confirm_contract(node_id?, commit)`: ambit stamps the contract hash. The contract is `intended` until confirmed, `stale` when scope files change after the commit (a warning).
- Every authoring tool takes an optional `caused_by` (a decision, decision answer or finding id): accepting the proposal appends an `amendment` for each node it changed.
- `list_inbox` rows gain kind `request`; build order items gain `requests_open` and `requested_by`.

#### `list_inbox(assignee?, node_id?)`

Direct, read-only. What is waiting on someone, most blocking first: `{rows: [{kind, key, node_id,
node_name, assignee, blocks_count, at, severity?, text, reason?, ...payload}]}`. Kinds: `decision`,
`owner` (a finding an agent sent back with `needs_owner`; `reason` is the agent's), `finding`, `sync`
(text out of date), `review` (a node in `needs_review`, `blockers` = why done is refused), `gate`
(uncleared human gate) and `proposal` (pending, with id, source, time and nodes touched).
`assignee` is `human` or `agent` (a finding handed to an agent); `assignee: agent` lists what is
yours to fix. `blocks_count` is how many unfinished nodes wait on the row's node. The UI inbox shows
the same list (`GET /api/inbox?assignee=&node=`).

#### `check_contract_sync(node_id, worktree?)`

Direct, read-only. Compares a node with the docs it points at: every path in `references` and
the `ref` of every relationship contract touching the node must exist and be non-empty in the
checkout, and the contract must not have changed since the node was last marked `in_progress`
or `done`. Returns `{node_id, pass, has_contract, contract_changed, references:[{path, source,
exists, status}], problems}` where `source` is `references` or `contract`.

#### Subagent guidance

Give a subagent that implements a node the read-only tools: `get_context`, `check_scope`,
`get_readiness`, `check_drift`, `get_build_order`, `get_graph`, `list_proposals`, `get_proposal`,
`list_icons`, `get_started`, `check_model`, `check_deliverables` and `check_contract_sync`.
All of them carry the MCP `readOnlyHint` annotation. `run_verify` and `check_dependents`
execute shell commands, so they do not carry it (they are annotated `destructiveHint` and
`openWorldHint`), clients should not auto-approve them, and implementers do not get them: the
architect (parent) runs them. Keep `run_verify`, `check_dependents`, the staging tools, `update_node_status` and `wait_for_proposal`-driven
decisions in the parent agent, and have the parent write documentation deliverables itself
rather than delegating them. The brief ends with this rule.

#### `get_proposal(proposal_id)` and `wait_for_proposal(proposal_id, timeout_s?)`

`get_proposal` returns `{proposal_id, status, source, summary, operations[]}` where `status`
is `pending`, `accepted`, `rejected`, `partial` (some accepted, some rejected) or
`withdrawn` (deleted). Finished proposals are kept as records under
`.arch/.proposals/.resolved/` (the 100 most recently resolved), so the answer survives accept and reject.
`wait_for_proposal` blocks until the proposal is no longer pending or `timeout_s` passes
(default 60, at most 300) and returns the same state plus `state` (same as `status`) and
`timed_out`. On timeout it returns `{state: "pending", timed_out: true, hint: "still pending,
call again"}`; that is not an error, the architect has not decided yet. Staging tools point to
it, so an agent need not ask the architect to reply "accepted".

Operations within one `seed_model` call may reference each other in `parent_id` and
`depends_on` in any order; creates are ordered parent-first and dependency-first before
staging. A real cycle is still rejected.

## Invariants (Must Always Hold)

1. **No authoring tool modifies the canonical model.** They write only to
   `.arch/.proposals/`.
2. **Every staged tool's response states that the change is proposed, not applied.**
3. **Only `update_node_status` writes canonically.** Any future tool that writes directly
   requires an ADR.
3a. **Only `update_node_status` is gated, and the stage is human-only.** No MCP tool writes
   the project stage or the active method (no tool takes a `stage` or `method` argument);
   they change only through the UI, `ambit stage|method set` or `PUT /stage|/method`.
   Authoring tools, `check_scope`, `get_context`, `check_model` and `get_started` are never
   gated. The gate binds the MCP tool path only: `update_node_status` re-reads `config.json`
   and checks the gate and writes the status under one lock, so a stage change from another
   process is honoured at once, but an agent with a shell could still run `ambit stage set`
   or edit `config.json` directly. It is a guard rail for tool-driven agents, not a security
   boundary.
3b. **Clearing a human gate is human-only.** `gates_cleared` lives in the gitignored `local.json`
   and is set through `PUT /gates`; no MCP tool reads it for writing. `run_verify` and
   `check_dependents` execute the committed model's `verify` commands, so they are not annotated
   read-only (`destructiveHint` and `openWorldHint` instead); every other read tool carries the
   MCP `readOnlyHint`.
3c. **Accepting is human unless the policy says otherwise.** No MCP tool changes
   `proposal_policy`. `accept_proposal` exists only under `--role architect`, only works with
   the policy on in the build stage, never accepts the caller's own proposal, and every accept
   is audited. The check on session identity is a guard rail like the stage gate, not a
   security boundary: an agent with a shell can edit `config.json`.
4. **All tools go through `ambit-core`.** No MCP-specific validation or write path exists.
5. **`get_context` names forbidden paths explicitly.** Omission is not prohibition.
6. **`check_scope` and `ambit check` share one implementation.** They cannot disagree about
   whether a file is in scope; if they can, the contract is broken.
7. **MCP never requires `ambit start`.** The two processes are independent.
8. **`id` is never settable.** Not on create, not on update.
9. **ambit makes no outbound model-provider calls.** No tool in this surface talks to an
   LLM. Generation is the harness's job entirely.

## Error Handling

- **Unknown `node_id`** — error naming the ID, listing nothing. Do not fuzzy-match to a
  similar ID; a wrong node silently accepted is worse than a failed call.
- **Invalid `status`** — error listing the six valid values.
- **Status refused by the stage gate** — error naming the status, stage and method, and
  saying a human must advance the stage.
- **`delete_node` on a node with children** — rejected at proposal time with the child count
  and names, so the agent can reparent or delete them first.
- **`create_node` or `update_node` producing a hierarchy cycle** — rejected at proposal time.
- **Relationship endpoint naming a missing node** — rejected at proposal time.
- **Attempt to set `id`** — rejected, with the reason: IDs are immutable, rename via `name`.
- **Model integrity warnings** (orphans, dangling references) — surfaced on the call that
  encountered them, not swallowed. An agent working against a broken model should be told.
- **Ignore entries ineffective** — warned loudly, consistent with `ambit start` and
  `ambit check`.

## Examples

### Minimal valid call and response

`check_scope`:

```json
{
    "node_id": "payments-service",
    "files": ["src/payments/authorise.ts", "src/orders/create.ts"]
}
```

```json
{
    "results": [
        { "path": "src/payments/authorise.ts", "allowed": true },
        {
            "path": "src/orders/create.ts",
            "allowed": false,
            "rule": "outside_scope",
            "node": "orders-service",
            "detail": "belongs to orders-service; not in the scope declared for payments-service"
        }
    ]
}
```

### Staged call, showing the required response framing

`create_node`:

```json
{
    "name": "Refunds Service",
    "type": "service",
    "parent_id": "platform",
    "implementation": ["src/refunds/**"],
    "spec": "# Refunds Service\n\nOwns refund issuance..."
}
```

```json
{
    "proposal_id": "p-20260927-1043-a91f",
    "applied": false,
    "message": "Proposed 1 node (Refunds Service) as proposal p-20260927-1043-a91f. This has NOT been applied to the model. The architect must accept it in the ambit UI before it takes effect."
}
```

### Invalid example, with expected handling

```json
{
    "node_id": "payments-servic",
    "status": "done"
}
```

Expected handling: error naming the unknown ID. No fuzzy match to `payments-service`, and
no write. Marking the wrong node done is a silent corruption of the architect's view of what
is finished.

### Operational notes

- `get_context` output is the highest-leverage prompt in the product. Changes to its framing
  should be recorded in [`docs/decisions/`](../decisions/) with what was observed, not made
  silently.
- `check_scope` is cheap and intended to be called repeatedly. Nothing rate-limits it.
- Proposals accumulate; nothing in v1 expires them. See
  [ADR-0002](../adr/0002-agent-interface-and-review-gate.md) follow-ups.

### References

- ADR: [`docs/adr/0002-agent-interface-and-review-gate.md`](../adr/0002-agent-interface-and-review-gate.md)
- Canonical spec: [`docs/planning/spec-v1.md`](../planning/spec-v1.md) Section 8
- Related contracts: [`proposals.md`](proposals.md),
  [`arch-model-format.md`](arch-model-format.md)
- Enforcement:
  [`docs/architecture/enforcement-model.md`](../architecture/enforcement-model.md)
