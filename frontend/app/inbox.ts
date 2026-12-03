import type { BuildItem, BuildOrder, LedgerDecision, LedgerFinding } from "./api";

// The human inbox: everything waiting on a person, in the order they should look at it.
// Pure so it can be tested without a DOM.

export type InboxRow =
    | { kind: "finding"; key: string; nodeId: string; nodeName: string; blocks: number; finding: LedgerFinding }
    | { kind: "decision"; key: string; nodeId: string; nodeName: string; blocks: number; decision: LedgerDecision }
    | { kind: "review"; key: string; nodeId: string; nodeName: string; blocks: number; item: BuildItem; blockers: string[] }
    | { kind: "sync"; key: string; nodeId: string; nodeName: string; blocks: number; recordIds: string[] }
    | { kind: "gate"; key: string; nodeId: string; nodeName: string; blocks: number; gateIndex: number; gateKind: string; note?: string };

export type InboxInput = {
    plan: Pick<BuildOrder, "order"> | null;
    findings: LedgerFinding[];
    decisions: LedgerDecision[];
    // Why the server would refuse done, per node awaiting review (from GET /findings).
    doneBlockers?: Record<string, string[]>;
    // Nodes whose spec or contract disagrees with a recorded finding or decision (GET /findings).
    textStale?: Record<string, string[]>;
};

const SEVERITY_RANK: Record<string, number> = { blocker: 0, major: 1, minor: 2 };
const KIND_RANK: Record<InboxRow["kind"], number> = { decision: 0, finding: 1, sync: 2, review: 3, gate: 4 };

// Rows are ordered by how many unfinished nodes they hold up (most first), then by kind
// (decisions, findings, reviews, gates), then blocker findings before lesser ones.
export function buildInbox({ plan, findings, decisions, doneBlockers = {}, textStale = {} }: InboxInput): InboxRow[] {
    const items = new Map<string, BuildItem>();
    for (const it of plan?.order ?? []) items.set(it.id, it);
    const nameOf = (id: string) => items.get(id)?.name ?? id;
    const blocksOf = (id: string) => items.get(id)?.blocks_count ?? 0;

    const rows: InboxRow[] = [];
    for (const f of findings) {
        // Handed to an agent: not waiting on the person, listed apart.
        if (f.assignee === "agent") continue;
        const id = f.node_id ?? "";
        rows.push({ kind: "finding", key: f.id, nodeId: id, nodeName: nameOf(id), blocks: blocksOf(id), finding: f });
    }
    for (const d of decisions) {
        // A decision can name several nodes; it holds up the union, so count the largest and list the first.
        const ids = [...new Set([...(d.node_id ? [d.node_id] : []), ...(d.affects ?? [])])];
        const id = ids[0] ?? "";
        rows.push({ kind: "decision", key: d.id, nodeId: id, nodeName: id ? nameOf(id) : "Project", blocks: Math.max(0, ...ids.map(blocksOf)), decision: d });
    }
    for (const [id, recordIds] of Object.entries(textStale)) {
        rows.push({ kind: "sync", key: `sync:${id}`, nodeId: id, nodeName: nameOf(id), blocks: blocksOf(id), recordIds });
    }
    for (const it of plan?.order ?? []) {
        if (it.done) continue;
        if (it.status === "needs_review") {
            rows.push({ kind: "review", key: `review:${it.id}`, nodeId: it.id, nodeName: it.name, blocks: it.blocks_count ?? 0, item: it, blockers: doneBlockers[it.id] ?? [] });
        }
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

export function agentFindings(findings: LedgerFinding[]): LedgerFinding[] {
    return findings.filter((f) => f.assignee === "agent");
}

// A ready-made instruction to paste into an agent session. ambit cannot message an agent.
export function agentPrompt(f: Pick<LedgerFinding, "id" | "node_id">): string {
    return `Resolve ambit finding ${f.id} on node ${f.node_id}: call get_node_round for ${f.node_id}, fix the finding, then call resolve_finding with finding_id ${f.id}, status resolved and a reason saying what you did.`;
}

// "blocking 3 nodes", or "" when nothing waits on it.
export function blockingText(count: number): string {
    if (count <= 0) return "";
    return `blocking ${count} node${count === 1 ? "" : "s"}`;
}

// "name (id)" so a person can match a name on screen to the id agents and files use.
export function labelWithId(name: string, id: string): string {
    if (!id) return name;
    return name && name !== id ? `${name} (${id})` : id;
}

// Nodes awaiting review that the server's done gate would let through (no blockers).
export function readyToMarkDone(rows: InboxRow[]): string[] {
    return rows.filter((r): r is Extract<InboxRow, { kind: "review" }> => r.kind === "review" && r.blockers.length === 0).map((r) => r.nodeId);
}

// Splits a refused done into the reasons it was refused and whether an override is offered, so
// the sheet can show them without repeating the API's sentence. Null for any other error.
export function parseRefusal(message: string): { reasons: string[]; override: boolean } | null {
    const match = /cannot be done:\s*([\s\S]+)$/.exec(message);
    if (!match) return null;
    const prompt = /;\s*pass override\b[\s\S]*$/;
    const reasons = match[1]
        .replace(prompt, "")
        // A reason can hold "; " inside parentheses, so only split outside them.
        .split(/; (?![^()]*\))/)
        .map((r) => r.trim())
        .filter(Boolean);
    return { reasons, override: prompt.test(match[1]) };
}

// True when a refused done can only be bypassed with an override reason: the server's answer was
// the ledger gate (409), not a network or lookup error.
export function isGateRefusal(message: string): boolean {
    return /cannot be done|ledger gate|completion policy/i.test(message);
}
