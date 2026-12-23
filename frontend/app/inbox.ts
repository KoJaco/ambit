import type { InboxRow, LedgerFinding } from "./api";

// The inbox itself is built by the server (GET /inbox, the list_inbox tool): findings, owner
// questions, decisions, text drift, reviews, gates and pending proposals, most blocking first.
// This file holds the pure helpers the sheet needs.

export type { InboxRow };

// Rows waiting on a person, in the order the server sent them.
export function humanRows(rows: InboxRow[]): InboxRow[] {
    return rows.filter((r) => r.assignee !== "agent");
}

// Findings the owner handed to an agent: listed apart, not waiting on the person.
export function agentRows(rows: InboxRow[]): InboxRow[] {
    return rows.filter((r) => r.assignee === "agent" && r.finding);
}

// A ready-made instruction to paste into an agent session. ambit cannot message an agent.
export function agentPrompt(f: Pick<LedgerFinding, "id" | "node_id">): string {
    return `Resolve ambit finding ${f.id} on node ${f.node_id}: call get_node_round for ${f.node_id}, fix the finding, then call resolve_finding with finding_id ${f.id}, status resolved and a reason saying what you did. If it is not yours to close, call resolve_finding with status needs_owner and a reason.`;
}

// "blocking 3 nodes", or "" when nothing waits on it.
export function blockingText(count: number): string {
    if (count <= 0) return "";
    return `blocking ${count} node${count === 1 ? "" : "s"}`;
}

// "name (id)" so a person can match a name on screen to the id agents and files use.
export function labelWithId(name: string | undefined, id: string | undefined): string {
    const n = name ?? "";
    const i = id ?? "";
    if (!i) return n;
    return n && n !== i ? `${n} (${i})` : i;
}

// Nodes awaiting review that the server's done gate would let through (no blockers).
export function readyToMarkDone(rows: InboxRow[]): string[] {
    return rows.filter((r) => r.kind === "review" && (r.blockers ?? []).length === 0 && r.node_id).map((r) => r.node_id as string);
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

// "3 days ago"-style age for a proposal or finding timestamp; "" when unknown.
export function ageText(at: string | undefined, now: number = Date.now()): string {
    const t = at ? Date.parse(at) : NaN;
    if (Number.isNaN(t)) return "";
    const s = Math.max(0, Math.round((now - t) / 1000));
    if (s < 60) return "just now";
    const units: [number, string][] = [[86400, "day"], [3600, "hour"], [60, "minute"]];
    for (const [size, name] of units) {
        if (s >= size) {
            const n = Math.floor(s / size);
            return `${n} ${name}${n === 1 ? "" : "s"} ago`;
        }
    }
    return "";
}
