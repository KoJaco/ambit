# Contract: Local HTTP API

## Purpose

Defines the localhost HTTP surface that `ambit start` serves. It is the boundary between the
Go core and the browser SPA: graph reads scoped to a drill-down level, graph mutations,
layout cache persistence, proposal review, and a change-notification stream.

Consumer: the embedded React Router SPA, and nothing else. This is not a public API and is
not versioned for third parties.

## Scope

**In scope:** endpoint shapes, the drill-down query contract, the SSE stream, and the
security posture of a localhost-only server.

**Out of scope:** the MCP surface (see [`mcp-tools.md`](mcp-tools.md)), the model file
format (see [`arch-model-format.md`](arch-model-format.md)), and the proposal format (see
[`proposals.md`](proposals.md)).

## Versioning

- **Current version:** v1
- **Compatibility:** The API and the SPA are compiled into the same binary via `go:embed`
  and always ship together, so there is no version skew to manage between them.
- **Change policy:** Changes freely alongside the frontend. Any external consumer would be
  depending on an internal boundary.

## Definitions

- **Drill-down level** — a node's direct children plus the relationships among them. The
  unit of both rendering and layout.
- **Scoped query** — a server-side query returning exactly one level. As opposed to
  returning the whole graph and filtering in the browser.
- **Layout cache** — computed and manually-adjusted node positions, stored per level in the
  gitignored `.arch/.cache/layout/`.

## Contract Shape (Conceptual)

### Posture

Binds to **localhost only**. `ambit start` listens on `127.0.0.1:8080` unless `--addr` is
set. `--addr` accepts only a loopback IP (`127.0.0.1` or `::1`) and a port. `0.0.0.0`,
other interfaces, and hostnames are rejected before the process listens. No authentication,
because there is no remote caller and no account system — adding auth to a single-user
local process would be ceremony without a threat it addresses.

There is **no LLM proxy endpoint** and no model-provider configuration. ambit makes no
outbound calls to a model provider. This is the largest single deletion from the original
spec's HTTP surface; see [ADR-0002](../adr/0002-agent-interface-and-review-gate.md).

All mutation endpoints call `ambit-core`, the same path MCP takes. No HTTP-specific
validation exists.

### Static assets

The SPA is `go:embed`-ed and served from the root. Unmatched non-API paths fall back to the
SPA's entry document so client-side routes such as `/node/payments-service` resolve on a
hard refresh.

### Graph reads

- **Get a drill-down level** — `GET /levels/{nodeId}` returns the direct children of that
  node plus the relationships among them, plus the node itself for breadcrumb context.
  `GET /levels` is the root: nodes with no `parent_id`, and `node` is null.

  Optional `?expand=a,b` (comma-separated node ids; whitespace and empty entries ignored)
  asks for those groups to be shown open. The client sends the set it read from its layout
  cache. An id is honored only if it exists, is already visible on the level (a child of the
  level or a member of an expanded group), has children, and is at most 2 levels below the
  level. Anything else is ignored silently, and order and duplicates do not matter. The
  members of an expanded group are added to `children` as a flat list, directly after their
  group, so the client nests them by `group_id`. See
  [decision 0010](../decisions/0010-flat-first-groups-and-summary-nodes.md).

  Node summary fields (in `node` and `children`): `id`, `name`, `type`, `status`,
  `protected`, plus optional `icon`, `color`, `renderer`, and `schema` (presentation, see
  decision 0009; omitted when unset). `child_count` is the number of direct children
  (always present). `group_id` is the parent id when the node is a member of an expanded
  group. `expanded` is true on a node shown as an open group. `internal_rel_count` is the
  number of active relationships hidden inside a collapsed node that has children.
  `type_mix` is the node's direct children as `[{"type","count"}]`, sorted by count
  descending then type name (omitted for leaves). Summaries also carry `depends_on` (array of
  node ids, always present, `[]` when none) and `contract` (omitted when none), see decision
  0012.

  **Roll-up.** Let V be the visible nodes on the level. Each relationship endpoint resolves
  to its anchor: the nearest ancestor-or-self in V. For each active relationship:

  - Both anchors exist and differ: an entry in `relationships` between the anchors. When an
    endpoint was rolled up, the relationships for the same anchor pair merge into one edge
    with `aggregated: true`, `id` of the form `agg:{from}>{to}`, `members` (relationship ids,
    sorted), `kinds` (deduped, sorted), `label` `"N relationships"` (`"1 relationship"` for
    one), and `kind` set only when all members share one. `drillable` is true only when
    there is exactly one member and it is drillable. Edges between nodes that are both
    directly visible are not aggregated and keep their own `id`, `label` and `kind`.
  - Both anchors are the same node: hidden, and counted in that node's `internal_rel_count`.
  - Exactly one anchor exists: a crossing. `node_id` is the anchor in V, `direction` is
    `out` or `in`, and `other_id` is the real endpoint id (an id only). Crossings carry
    `label`, `kind`, `relationship_id` and `drillable`. The response does not include the
    other node, and the client must not invent one.

  `view_defaults` (`{"group_max": 8, "level_budget": 24}`) carries the effective settings
  from `config.json` so the client can pick default expanded groups. Edge `aggregated`,
  `members` and `kinds` are omitted on non-aggregated edges.

- **Get a relationship interior** — `GET /levels/relationships/{id}` returns member nodes,
  relationships among them, crossings, endpoint `context`, and warnings. Unknown id or an
  empty interior is 404.

- `PUT /relationships` — upsert. With `id` omitted, an existing edge with the same `from`,
  `to` and `label` is updated in place (an omitted `kind` keeps its kind); otherwise a new
  edge is created (returns the id). Because the match includes the label, distinct
  unlabelled `A -> B` edges are merged into one. With `id` set, only `label`, `kind` and
  `contract` are updated; `from`/`to` are never changed through this endpoint (endpoint
  moves happen only via a staged `set_relationship` with `relationship_id`).
  `from` and `to` are required on create. Optional
  `contract` `{format?, ref?, text?}`: omitted leaves an existing edge's contract unchanged,
  `{}` clears it. Relationship reads (level `relationships`, relationship-level
  `relationship`/`relationships`, and this response) expose `contract` when set and omit it
  otherwise; aggregated edges never carry one. Crossings do not carry it (fetch via the
  relationship id).

- `DELETE /relationships/{id}` — removes the edge and cascades interior members.

  Layout cache key for a relationship level is `_rel_{id}` (not the route path).

  **This endpoint must never return the whole graph.** It is the one genuinely
  performance-relevant decision in the architecture: React Flow is fed a level, and
  filtering a full graph in the browser is the thing being avoided. See
  [`docs/architecture/frontend.md`](../architecture/frontend.md).

- **Get a single node** — `GET /nodes/{id}` returns the structured fields and the
  markdown. Unknown id is 404 and the message names the id.

- **Get model integrity warnings** — `GET /integrity` returns orphans and dangling
  references. The same list rides on `GET /levels` and `GET /levels/{nodeId}` as
  `warnings`. Warnings never block a read. Each warning names the node or the file.

- **Get project constraints** — `GET /constraints` returns
  `{"constraints": [{"id","text","severity"}]}` in file order (`[]` when none).

- **Ledger** — `GET /ledger[?node=]`, `GET /findings`, `POST /ledger/{kind}`; `PATCH /nodes/{id}`
  with `status: "done"` returns 409 while the ledger blocks it unless the body has `override`.
  See [`ledger.md`](ledger.md).
- **Get the build order** — `GET /build-order` (optional `?scope=<nodeId>`, unknown id is 404;
  `?compact=true` and `?ready_only=true`) returns
  `{"scope"?, "order": [{"id","name","status","done","wave","class","depends_on","blocked_by",
  "contract_changed"?,"gates"?,"gated_by"?,"human_gates"?: [{"index","kind","note"?,"cleared"}], "blocks_count": n}],
  "waves": [[id]], "cycles": [[id]], "unordered": [id], "externals": [{"id","name","status",
  "human_gates"?}], "ready_now": [id], "startable": [id], "in_flight": [id], "max_parallel": n, "parallel_set": [id]}`. `blocks_count` is how many unfinished nodes wait on the item, directly or through others. `class` is
  `agent-parallel`, `needs-human` (an uncleared human gate) or `blocked`. Nodes with
  `external: true` are not in `order` or `waves` and never block. `ready_now` is the ordered
  nodes that are not blocked, done or external; `parallel_set` is a greedy packing of the `agent-parallel` ones among them into
  non-overlapping `implementation` globs and `max_parallel` its size. With `compact`, each order
  item is `{"id","class","wave","done"?}` and `externals` is an array of ids; with `ready_only`,
  `order` holds only the `ready_now` items and `waves` is `[]`. Advisory, read-only. See
  decisions 0012 and 0014.

- **Clear a human gate** — `PUT /gates` with `{"node_id","index","cleared"}` (all three
  required; `index` is the position in the node's `human_gates`) marks that gate cleared or not
  for this user. The state is stored under `gates_cleared` in the gitignored `.arch/local.json`
  (`"<nodeID>#<hash of kind and note>"`, kept across a node rename, pruned when the node or gate goes away) and
  shows up as `cleared` in `GET /build-order`. Returns `{"node_id","index","cleared"}`. Unknown
  node is 404, an index out of range is 400. There is deliberately no MCP equivalent.

- **List icons** — `GET /icons` returns `{"icons": [{"id", "label"}]}`, the closed icon
  registry in display order with a one-line label each.

### Graph mutations

These **write directly** to the canonical model through `ambit-core`. Architect edits made
in the UI need no review gate — the human is already in the seat. This is the asymmetry
with MCP, where the same operations are staged.

- `POST /nodes` — create. The id is derived from the name unless the body carries an optional `id`
  (a valid slug), which is used as-is; an id already in use is rejected like any
  other create conflict. Undo of a node delete relies on this to restore the same id.
- `PATCH /nodes/{id}` — update. `status` is a normal field. Omitted fields are left
  unchanged.
- `POST`/`PATCH /nodes` bodies also take the optional build-planning fields `external`,
  `human_gates`, `deliverables`, `references`, `shared`, `milestones` and `gates` (see
  `arch-model-format.md`); on PATCH omitted means unchanged and `[]` / `false` clears. Node
  responses return each non-empty one. A bad gate kind, an absolute or `..` path, a cap
  overflow or an unknown gate id is 400; a gate that creates a dependency cycle is 409.
- `POST`/`PATCH /nodes` bodies also take `depends_on` (array of node ids) and `contract`
  (`{payloads?, invariants?, errors?, owns_data?}`). On PATCH, omitted means unchanged,
  `[]` / `{}` clears. Node responses and level summaries return `depends_on` (always an
  array) and `contract` (omitted when none). A dependency cycle or deleting a node that
  others depend on is 409; an invalid contract or unknown/duplicate/self dependency is 400.
- `PUT /constraints` — body `{"constraints": [{"id","text","severity"?}]}` replaces the whole
  list directly (the architect's own surface; agents stage `set_constraints` instead).
  Validates (unique slug ids, text 1..300, severity `must`|`should` defaulting to `must`, at
  most 24; failures are 400) and returns the stored list as `GET /constraints` does.
- `DELETE /nodes/{id}` — delete.
- `PUT /relationships` — set the directed edge `from` → `to`, with `label` and `kind`.

A validation failure is 409 (or 400 for `ErrBadOperation`, bad contract, bad constraint, bad
dependency) and the message is the core error, which names the node and
the rule. There is no HTTP-specific validator.

- `GET /assignment` — the active assignment, always 200. `{"node_id": "<id>",
  "assigned_at": "<RFC3339>"}` when set, `{"node_id": null}` when none. If the stored node
  no longer exists the assignment is returned as stored plus `"dangling": true` (never 404;
  `ambit check` treats it as a warning too).
- `PUT /assignment` — body `{ "node_id", "assigned_at"? }`. Calls `SetAssignment`. Stored
  only in `local.json`. Does not change the node's `status`. An unknown node is 404.
  Node summaries in `/levels*` and `GET /nodes/{id}` carry `"assigned": true` on the
  assigned node only (omitted otherwise). It is a view field computed from `local.json`,
  not stored in node files. A `local.json` change emits `model-changed` (with no node ids),
  so clients refetch `GET /assignment`.
- `DELETE /assignment` — calls `ClearAssignment`. Leaves every node file alone.

### Method, stage and model lint

Workflow methods (ADR 0013). Reads are always 200; the PUTs are human-surface writes and
are not stage-gated. There is no auth beyond the loopback bind.

- `GET /method` — the active method: `{id, name, description, source ("builtin"|"user"),
  shadows_builtin?, extends?, guidance, brief_preamble, stages: [{id, name, preamble?}],
  initial_stage, stage: {id, name} | null, gates: {<stage>: [status]}, rules: [{id,
  severity: "off"|"advisory"|"enforced", params?}], include_drift}`. `rules` lists every
  known lint rule with its effective severity (unlisted rules are `off`).
- `GET /methods` — `{methods: [{id, name, description, source, shadows_builtin?, stages?:
  [id], active}]}`: built-ins in fixed order, then user methods by id.
- `PUT /method` — body `{id}`. Selects the method (policy only, no model data changes).
- `PUT /method/lint` — body `{rule, severity}` (`off|advisory|enforced`; empty severity resets to the method's own). Writes `method_overrides.lint` in `config.json` and returns the method. `GET /method` rules carry `severity` and `base_severity`. CLI: `ambit config lint <rule> off|advisory|enforced|reset`.
  Returns `{method, stage, previous_stage?, stage_reset?}`; `stage_reset: true` when the
  old stage was invalid in the new method and was reset to its initial stage (or cleared).
  Unknown id is 400 `unknown_method`.
- `GET /stage` — `{method: {id, name}, stage: {id, name} | null, stages: [{id, name,
  preamble?}]}`. `stage` is null and `stages` empty for a stage-less method.
- `PUT /stage` — body `{id}`. Returns the same shape as `GET /stage`. A stage-less method
  is 409 `stage_unsupported`; an id not in the method is 400 `unknown_stage`.
- `GET /check-model?include_drift=1&all=1` — `{ok, method, stage?, findings: [{rule,
  severity, node_id?, relationship_id?, message}], counts: {advisory, enforced, total},
  drift?, drift_error?, method_warning?}`. Both flags are optional. `include_drift` is
  tri-state: absent follows the method's `check.include_drift`; `1`/`true`/`yes` forces
  drift on; `0`/`false`/`no` forces it off even when the method enables it. `all` is `1` or
  `true`. `method_warning` (string, omitted when none) is set when the method named in
  `config.json` did not load and the result was computed under `freeform`, so that
  method's enforced rules were not checked. Never blocks anything.

### Parts, scope and proposal policy

Human-surface writes (no auth beyond the loopback bind). Decisions 0016 and 0017.

- `GET /parts` — `{scope: "whole"|"partial", parts: [{id, name, include: [glob],
  root_node_ids: [id]}]}`.
- `PUT /parts` — body `{scope?, part?}` with at least one. `part` adds or replaces the part with
  that id; `scope` sets `whole` or `partial`. Returns the `GET /parts` shape. `400` for an invalid
  id, glob, bound (24 parts, 32 globs, 64 roots) or scope. A root id naming no node is accepted
  (a load warning).
- `DELETE /parts/{id}` — removes a part; returns the `GET /parts` shape; `400` for an unknown id.
- `GET /policy/proposals` — `{auto_accept, stage, effective, reason?}`; `effective` is true only
  when `auto_accept` is on and the stage is `build`.
- `PUT /policy/proposals` — body `{auto_accept: bool}` (required). Returns the same shape. This is
  the only way to change the policy; no MCP tool can.
- `GET /proposals/audit?since=<RFC 3339>&actor=<actor>` — `{entries: [{ts, proposal_id, actor:
  "architect-agent"|"human", origin_hash?, accepter_hash?, ops: [{index, op, node, rule,
  diff_summary}]}]}`, oldest first, at most the newest 1000. `rule` is the policy rule for an
  architect-agent entry and `"human"` for a human accept-all. Per-operation accepts are not
  logged. The log is `.arch/.proposals/audit.jsonl` (gitignored, append-only); origins appear only as
  short hashes. `400` for a bad `since`.
- `GET /proposals/audit/digest?since=&actor=` — `{since?, actor?, proposals, ops, by_rule: [{rule,
  count}], entries}`; `actor` defaults to `architect-agent`. A mixed rule such as
  `dependency-add-acyclic,spec-text` counts under each rule.
- `GET /proposals/{id}` rows for `set_part` carry `current_part` and `proposed_part`.

### Layout

- `GET /layout/{key}` — cached positions for one level, or `{"positions":[]}` when that
  file is missing. A missing cache is not an error.
- `PUT /layout/{key}` — stores `{ "positions": [{ "id", "x", "y" }] }` under
  `.arch/.cache/layout/<key>.json`.

`{key}` for `/node/:nodeId` is that node id. `/` has no node id; its key is `_root`.
When groups are open on a level (`?expand=`), the client appends `~<hash>` to that key, where
`<hash>` is the 8-hex-digit FNV-1a hash of the sorted expanded ids (nothing is appended when no
group is open). Each expanded set therefore has its own file, and positions of group members
are relative to their group. The `~` suffix is the client's convention; the server treats the
key as opaque.

Create, delete, and reparent remove the base key and every `<key>~*` variant file for that
level (exact prefix match `<key>~` inside the layout directory only). The client still uses a
cached layout only when it has a position for every visible node and no others, as a safety net.

The stored `Layout` is typed (`positions`, `ports`, `attachments`) and has no field for view
modes, so the group/summary view modes are not stored here. The client keeps them in browser
`localStorage` per base level key.
`_root` cannot collide with a node id, because ids match `^[a-z0-9]+(-[a-z0-9]+)*$`.

Layout writes touch only `.arch/.cache/layout/`. They never write to the canonical model,
which has no coordinates by design. Create, delete, and reparent delete that level's cache
file and its `~<hash>` variants so the client recomputes. A field edit does not.

### Proposals

- **List proposals** — pending proposals with their operations and per-operation staleness
  computed against current state. Staleness is computed server-side at read time, not stored
  in the manifest, because the node can change after the manifest is written.
  Each proposal also carries `change_set` and `depends_on_proposal` when set (the list, the diff
  and the state responses); a `rename_node` operation has `new_id` implied by its `proposed.id`.
- **Get a proposal diff** — for each operation, the current state and the proposed state,
  ready to render. A `set_relationship` row's `relationship` carries `contract_cleared: true`
  (omitted otherwise) when the staged contract is explicitly empty and clears the edge's
  contract.
- **Accept an operation** — applies it atomically. Requires an explicit confirmation flag
  when the operation is stale.
- **Reject an operation** — marks it rejected.
- **Accept-all / reject-all within a proposal** — convenience over the per-operation
  endpoints. Accept-all **skips stale operations** and reports which were skipped; it must
  never sweep a stale operation through.
- **Delete a proposal** — discards it wholesale (kept as a `withdrawn` record).
- **Proposal state** — `GET /proposals/{id}/state` answers for pending and finished
  proposals: `{proposal_id, status, operations[]}` with status `pending`, `accepted`,
  `rejected`, `partial` or `withdrawn`.
- **Restage** — `POST /proposals/restage` `{ "proposal_id", "operations"?: [index] }` copies
  the accepted operations (all of them when omitted) of a pending or finished proposal into a
  new pending proposal and answers `201 {"proposal_id"}`. Base hashes are kept, so it is not
  stale when the model was first restored to its pre-accept state. `400` when an index is
  not an accepted operation, `404` for an unknown proposal.
- **Stage a group / ungroup / reparent proposal** — canvas structure edits never write
  silently; each stages exactly one proposal (multi-operation, reviewed like any other) and
  answers `201` with the same body as `GET /proposals/{id}`. Nothing in `.arch/nodes/`
  changes until the operations are accepted.
  - `POST /proposals/group` `{ "node_ids": ["a","b"], "name": "Backend", "type"?: "container",
    "icon"?: "…", "color"?: "…" }`. Source `group_nodes`. Operations: `create_node` for the
    container (id derived from the name like `create_node`, so a collision gets `-2`; parent
    is the selection's shared parent or root; status `draft`; no renderer), then one
    `update_node` (`fields: ["parent_id"]`) per selected node. Errors: `400` fewer than 2
    nodes, duplicates, different parents, an ancestor/descendant pair, a node inside a
    relationship; `404` unknown id; `409` empty name; invalid icon/color is `400`.
  - `POST /proposals/ungroup` `{ "node_id": "container", "delete_container"?: false }`.
    Source `ungroup_node`. Operations: one `update_node` per direct child moving it to the
    container's parent (or root, or the container's relationship), then, only when
    `delete_container` is true, `delete_node` for the container. Default keeps the container
    as a leaf. `400` if the container has no children, or if `delete_container` is set while
    relationships are attached (deleting a node drops its relationships; keep the container
    or remove them first). Relationships reference node ids and are never rewritten.
  - `POST /proposals/reparent` `{ "node_id": "x", "new_parent_id": "y" }` (`""` = root).
    Source `reparent_node`. A single `update_node` (`parent_id`). `400` if already there,
    `409` on a cycle or unknown parent, `404` unknown node. Used when a node is dragged out of a group.

### Events (SSE)

A single one-way stream at `/events`, driven by `fsnotify` in the Go process.

Event kinds, sent as SSE `event:` names. The client cannot send on this stream.
Proposal events are not emitted yet.

- `model-changed` — a node file, `index.json`, or `local.json` changed on disk, whether from a UI write,
  an MCP status write, or the architect's editor. `data` is
  `{ "node_ids": ["…"], "relationship_ids": ["…"] }`.
- `proposals-changed` — a proposal was staged, resolved, or deleted. Not emitted until the
  review gate. A client built now must ignore event names it does not handle.
- `integrity-changed` — the warning set changed.

SSE rather than WebSocket because the traffic is strictly one-directional, the browser has
the HTTP API for anything it needs to send, and SSE reconnects automatically where a
WebSocket needs reconnection logic written and debugged. See
[ADR-0003](../adr/0003-runtime-and-distribution.md).

### Startup checks

On `ambit start`, before serving: verify via `git check-ignore` that `local.json`,
`.arch/.cache/`, and `.arch/.proposals/` are actually ignored. Warn loudly if not. This
covers `init` having run before `git init`, a pre-existing `.gitignore` merging oddly, or an
entry being edited out later.

## Invariants (Must Always Hold)

1. **Binds to localhost only.** Never `0.0.0.0`.
2. **The level endpoint returns one level.** Never the full graph.
3. **All mutations go through `ambit-core`.** No HTTP-specific write or validation path.
4. **Layout writes never touch canonical files.**
5. **A stale proposal operation cannot be accepted without an explicit confirmation flag**,
   and accept-all skips rather than sweeps.
6. **Accepting an operation is atomic** — `.json`, `.md`, and `index.json` together.
7. **The SSE stream is one-way.** The client never sends over it.
8. **Unmatched non-API routes fall back to the SPA document**, so client routes survive a
   refresh.
9. **The ignore check runs before serving**, every start.

## Error Handling

Conventional HTTP semantics: `404` for an unknown node or proposal, `400` for a malformed
request, `409` for a validation conflict such as a hierarchy cycle or accepting a stale
operation without confirmation, `500` for an unreadable or malformed model.

Error bodies are `{"error": "<message>"}`. The workflow-method errors add a stable `code`
(additive; other errors carry none): `stage_gate` (409), `completion_gate` (409), `unknown_method` (400),
`bad_method` (409), `unknown_stage` (400), `stage_unsupported` (409). Clients should branch on `code`, not on the message.

Every error body carries a human-readable message naming the specific node, operation, or
rule involved. These surface directly in the architect's UI, so "invalid request" is not an
acceptable message.

Model integrity warnings are **not** errors. They ride alongside successful responses; a
model with a dangling reference still loads and still renders.

## Examples

### Minimal valid example

A drill-down level response for `platform`:

```json
{
    "node": { "id": "platform", "name": "Platform", "type": "boundary" },
    "children": [
        { "id": "orders-service", "name": "Orders Service", "type": "service", "status": "done" },
        { "id": "payments-service", "name": "Payments Service", "type": "service", "status": "assigned" }
    ],
    "relationships": [
        {
            "from": "orders-service",
            "to": "payments-service",
            "label": "requests authorisation",
            "kind": "sync"
        }
    ],
    "crossings": [
        {
            "node_id": "orders-service",
            "direction": "out",
            "label": "settles",
            "kind": "async",
            "other_id": "billing"
        }
    ],
    "warnings": []
}
```

Only the children of `platform` and only the relationships among those children. A
relationship from `orders-service` to a node outside this level is a `crossings` entry.
`other_id` names the far endpoint. It is not a node in this response, and the client
renders a boundary marker instead of inventing that node. `GET /levels` uses the same
shape with `"node": null`. Each node object includes `status` and `protected`. Markdown,
`implementation`, and `scope` are not on this response.

### Invalid example, with expected handling

Accepting a stale operation without confirmation:

```json
{
    "proposal_id": "p-20260927-1102-77b0",
    "operation": "update_node:payments-service"
}
```

Expected handling: `409`, with a message stating the operation is stale, naming the node,
and stating that `confirm_stale` is required to apply over the architect's newer edit. No
write occurs.

### Operational notes

- Everything is served from an in-memory index, so reads are effectively free at this scale.
- The SSE stream is the only long-lived connection.
- A second `ambit start` on the same project is a supported-but-untested state; both
  processes would watch the same files. v1 has no cross-process locking — see
  [ADR-0003](../adr/0003-runtime-and-distribution.md).

### References

- ADR: [`docs/adr/0003-runtime-and-distribution.md`](../adr/0003-runtime-and-distribution.md)
- Canonical spec: [`docs/planning/spec-v1.md`](../planning/spec-v1.md) Section 9
- Related contracts: [`proposals.md`](proposals.md),
  [`arch-model-format.md`](arch-model-format.md)
- Frontend behaviour: [`docs/architecture/frontend.md`](../architecture/frontend.md)
