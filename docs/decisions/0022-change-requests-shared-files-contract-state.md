# 0022: Change requests, shared files, contract state, amendment links

## Date
2026-12-23

## Summary
Nodes can ask each other for changes without the architect relaying them. Manifests and lockfiles
get an owner called "shared". A node's contract says whether anyone has confirmed the code
implements it. A model change can name the decision or finding that caused it.

## Decision
1. **Change requests.** `change_request` `{from, to, text, paths?, blocks_source}` is stored under the
   target node; `request_status` `{ref, status, reason?, commit?}` moves it: open, then accepted or
   declined (a reason is required), then done. Declined and done are final. Accepting and declining
   are for an architect session or a human; done is for the node asked or the architect. A scoped
   session files only as its own node. Requests are advisory. With `blocks_source` the filing node's
   readiness shows a `request` line that fails until the request is done or declined, which also
   stops an architect marking it done. Requests show in the target's brief, the filer's brief, build
   order (`requests_open`, `requested_by`) and the inbox (open ones only).
2. **Shared paths.** `shared_paths` in `.arch/config.json` (`ambit config shared-path add <glob>`).
   A file outside a node's scope that matches one is reported as `shared`, never a violation, needs
   no change note, shows in attribution as `shared_touched` and counts as owned for drift. It is
   shown read-only in the method sheet.
3. **Contract state.** `contract_confirm` `{node_id, commit}` (MCP `confirm_contract`, CLI, HTTP).
   Ambit stamps the contract fingerprint; the caller cannot. The state is derived: `intended` with no
   confirm or when the contract changed since, `confirmed`, and `stale` when files in the node's
   scope changed after the confirmed commit (whitespace ignored). Stale is a warning an
   `acknowledge` clears, never a gate. The brief labels the contract "intended, not yet in code"
   until confirmed.
4. **Amendment links.** A proposal may carry `caused_by` (a decision, decision answer or finding).
   When operations are accepted ambit appends an `amendment` for each node changed, after the
   accept succeeded. A rolled-back accept writes none. Provisional apply stays deferred.

## Consequences
- The architect stops transcribing cross-node asks; the ask has an owner and a status.
- Manifest edits stop forcing plumbing branches or change notes.
- Whether a contract is real shows without anyone judging it: ambit reports, people decide.

## Not in this stage
Provisional apply of amendments; recording status changes as records.
