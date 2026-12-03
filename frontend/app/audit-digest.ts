// Formatting and seen-state for the auto-accepted notification in the Inbox.
import type { AuditDigest, AuditEntry } from "./api";
import { proposalAge, proposalTimestamp } from "./proposal-meta";

export function shortProposalId(id: string): string {
    return id.length > 8 ? id.slice(0, 8) : id;
}

export function digestSummary(d: Pick<AuditDigest, "proposals" | "ops">): string {
    const p = `${d.proposals} ${d.proposals === 1 ? "proposal" : "proposals"}`;
    const o = `${d.ops} ${d.ops === 1 ? "change" : "changes"}`;
    return `${p} accepted automatically, ${o}.`;
}

export type EntryView = {
    key: string;
    shortId: string;
    age: string;
    timestamp: string;
    actor: string;
    ops: { key: string; text: string; rule: string }[];
};

export function opText(op: { op: string; node: string; diff_summary: string }): string {
    const head = op.node ? `${op.op} ${op.node}` : op.op;
    return op.diff_summary ? `${head}: ${op.diff_summary}` : head;
}

/** Newest first. */
export function entryViews(entries: AuditEntry[] | undefined, now: Date = new Date()): EntryView[] {
    return [...(entries ?? [])]
        .sort((a, b) => Date.parse(b.ts) - Date.parse(a.ts) || 0)
        .map((e, i) => ({
            key: `${e.proposal_id}-${e.ts}-${i}`,
            shortId: shortProposalId(e.proposal_id),
            age: proposalAge(e.ts, now),
            timestamp: proposalTimestamp(e.ts),
            actor: e.actor === "human" ? "Human" : "Architect agent",
            ops: (e.ops ?? []).map((o) => ({ key: `${e.proposal_id}-${o.index}`, text: opText(o), rule: o.rule })),
        }));
}

export function ruleLabel(rule: string): string {
    return rule === "human" ? "human accept" : rule;
}

// Seen entries are remembered by identity, not as a timestamp: localStorage is shared by every
// project served on the same port, and a time from one project would hide another's entries.
export const SEEN_KEY = "ambit.inbox.accepted-seen";
const MAX_MARKERS = 50;

export function entryMarker(e: Pick<AuditEntry, "ts" | "proposal_id">): string {
    return `${e.proposal_id}@${e.ts}`;
}

/** Splits the log (oldest first, as the server sends it) after the newest entry marked as seen. */
export function splitSeen(entries: AuditEntry[], markers: string[]): { seen: AuditEntry[]; unseen: AuditEntry[] } {
    const known = new Set(markers);
    let cut = 0;
    entries.forEach((e, i) => {
        if (known.has(entryMarker(e))) cut = i + 1;
    });
    return { seen: entries.slice(0, cut), unseen: entries.slice(cut) };
}

export function addMarker(markers: string[], marker: string): string[] {
    return [...markers.filter((m) => m !== marker), marker].slice(-MAX_MARKERS);
}

export function parseMarkers(raw: string | null): string[] {
    try {
        const value: unknown = JSON.parse(raw ?? "[]");
        return Array.isArray(value) ? value.filter((m): m is string => typeof m === "string") : [];
    } catch {
        return [];
    }
}

export function totals(entries: AuditEntry[]): { proposals: number; ops: number } {
    return { proposals: entries.length, ops: entries.reduce((n, e) => n + (e.ops?.length ?? 0), 0) };
}

export const AGENT_CLOSED_SEEN_KEY = "ambit.inbox.agent-closed-seen";
