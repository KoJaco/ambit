import type { ProposalDiff } from "./api";

// Where the canvas should go to show a proposal's first pending change: the level that holds the
// node, or (for a connection) the node it starts from, whose level the caller looks up.
export type PreviewTarget =
    | { kind: "level"; parentId: string | null }
    | { kind: "node"; id: string };

export function previewTarget(diff: ProposalDiff | undefined): PreviewTarget | null {
    const op = diff?.operations.find((o) => o.status === "pending");
    if (!op) return null;
    const snap = op.current ?? op.proposed;
    if (snap) return { kind: "level", parentId: snap.parent_id || null };
    const rel = op.relationship ?? op.current_relationship;
    if (rel?.from) return { kind: "node", id: rel.from };
    return null;
}
