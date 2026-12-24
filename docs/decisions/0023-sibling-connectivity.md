# 0023: Sibling connectivity guidance and the `sibling-isolated` rule

## Date
2026-12-24

## Summary
Agents that build out a group of nodes often leave some of them with no link to their siblings (the
template engine model had Guardrails, Export and Template schema each wired only to something
outside the group). Authoring guidance now leans toward connecting related siblings, and an
advisory lint rule points at the ones left isolated. Neither forces an edge.

## Decision
1. **Guidance.** `AuthoringGuidance` (briefs and the MCP authoring tool descriptions) says: when you
   build out a group, lean toward connecting each node to the siblings it really exchanges data or
   control with; a node with no real relationship to its siblings stays unconnected, so do not
   invent an edge to fill the picture. This sits next to the existing rule against edges that carry
   no information.
2. **Rule `sibling-isolated`.** For each parent with at least `min_siblings` (param, default 3)
   children, a child is reported when no relationship or `depends_on` joins it, or anything inside
   it, to a sibling, or anything inside a sibling. A group where no sibling links to any other (a list
   of screens, docs or schemas) is not reported; the rule is about the odd one out. Links that leave the group do not count. `note`
   and `external` nodes are neither reported nor counted, and relationship-interior nodes are
   skipped. The message tells the author to connect it only if a real relationship exists.
3. **Severity.** Advisory in `design-first` and `map-existing`, off in `freeform`. It is never
   enforced by default and has no per-node opt-out: an advisory finding on a node that truly stands
   alone is acceptable.

## Consequences
- The freeform brief golden and the design-first export goldens gain the guidance sentence, so the
  "freeform brief is byte-identical" promise in 0013 now means identical apart from authoring
  guidance changes.
- The rule cannot tell whether an edge is correct, only that a node has none to its siblings. A
  person still confirms the edges an agent proposes in Review.
