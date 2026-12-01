import type { BuildItem, BuildOrder, LedgerDecision, LedgerFinding } from "./api";

// The human inbox: everything waiting on a person, in the order they should look at it.
// Pure so it can be tested without a DOM.

export type InboxRow =
    | { kind: "finding"; key: string; nodeId: string; nodeName: string; blocks: number; finding: LedgerFinding }
    | { kind: "decision"; key: string; nodeId: string; nodeName: string; blocks: number; decision: LedgerDecision }
    | { kind: "review"; key: string; nodeId: string; nodeName: string; blocks: number; item: BuildItem }
    | { kind: "gate"; key: string; nodeId: string; nodeName: string; blocks: number; gateIndex: number; gateKind: string; note?: string };

export type InboxInput = {
    plan: Pick<BuildOrder, "order"> | null;
    findings: LedgerFinding[];
    decisions: LedgerDecision[];
};

const SEVERITY_RANK: Record<string, number> = { blocker: 0, major: 1, minor: 2 };
const KIND_RANK: Record<InboxRow["kind"], number> = { decision: 0, finding: 1, review: 2, gate: 3 };

// Rows are ordered by how many unfinished nodes they hold up (most first), then by kind
// (decisions, findings, reviews, gates), then blocker findings before lesser ones.
export function buildInbox({ plan, findings, decisions }: InboxInput): InboxRow[] {
    const items = new Map<string, BuildItem>();
    for (const it of plan?.order ?? []) items.set(it.id, it);
    const nameOf = (id: string) => items.get(id)?.name ?? id;
    const blocksOf = (id: string) => items.get(id)?.blocks_count ?? 0;

    const rows: InboxRow[] = [];
    for (const f of findings) {
        const id = f.node_id ?? "";
        rows.push({ kind: "finding", key: f.id, nodeId: id, nodeName: nameOf(id), blocks: blocksOf(id), finding: f });
    }
    for (const d of decisions) {
        // A decision can name several nodes; it holds up the union, so count the largest and list the first.
        const ids = d.affects?.length ? d.affects : d.node_id ? [d.node_id] : [];
        const id = ids[0] ?? "";
        rows.push({ kind: "decision", key: d.id, nodeId: id, nodeName: id ? nameOf(id) : "Project", blocks: Math.max(0, ...ids.map(blocksOf)), decision: d });
    }
    for (const it of plan?.order ?? []) {
        if (it.status === "needs_review") {
            rows.push({ kind: "review", key: `review:${it.id}`, nodeId: it.id, nodeName: it.name, blocks: it.blocks_count ?? 0, item: it });
        }
        if (it.done) continue;
        for (const g of it.human_gates ?? []) {
            if (!g.cleared) {
                rows.push({ kind: "gate", key: `gate:${it.id}:${g.index}`, nodeId: it.id, nodeName: it.name, blocks: it.blocks_count ?? 0, gateIndex: g.index, gateKind: g.kind, note: g.note });
            }
        }
    }
    return rows.sort(
        (a, b) =>
            b.blocks - a.blocks ||
            KIND_RANK[a.kind] - KIND_RANK[b.kind] ||
            (a.kind === "finding" && b.kind === "finding" ? (SEVERITY_RANK[a.finding.severity ?? "minor"] ?? 3) - (SEVERITY_RANK[b.finding.severity ?? "minor"] ?? 3) : 0) ||
            a.key.localeCompare(b.key),
    );
}

// "blocking 3 nodes", or "" when nothing waits on it.
export function blockingText(count: number): string {
    if (count <= 0) return "";
    return `blocking ${count} node${count === 1 ? "" : "s"}`;
}

// "name (id)" so a person can match a name on screen to the id agents and files use.
export function labelWithId(name: string, id: string): string {
    return name && name !== id ? `${name} (${id})` : id;
}

// Nodes in review whose ledger shows nothing in the way: the gate would let them through.
// openByNode counts blocker findings and unanswered decisions per node id.
export function readyToMarkDone(rows: InboxRow[], openByNode: Map<string, number>): string[] {
    return rows
        .filter((r): r is Extract<InboxRow, { kind: "review" }> => r.kind === "review")
        .filter((r) => (openByNode.get(r.nodeId) ?? 0) === 0)
        .map((r) => r.nodeId);
}

// Counts the blockers per node from the open findings and decisions (what the done gate reads).
export function openBlockersByNode(findings: LedgerFinding[], decisions: LedgerDecision[]): Map<string, number> {
    const m = new Map<string, number>();
    const bump = (id: string | undefined) => id && m.set(id, (m.get(id) ?? 0) + 1);
    for (const f of findings) if (f.severity === "blocker") bump(f.node_id);
    for (const d of decisions) for (const id of new Set([d.node_id, ...(d.affects ?? [])])) bump(id);
    return m;
}
