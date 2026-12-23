import type { LedgerRecord, RequestStatus, RequestView, LedgerSummary, Readiness, ReadinessLine, ReadinessState, VerifyState } from "./api";

// Plain-language evidence state for a node. "Not configured" and "not run" are never shown as
// a pass: absence of evidence is stated, not hidden.
export const VERIFY_LABEL: Record<VerifyState, string> = {
    pass: "Verified: every verify command passed",
    fail: "Verify failed",
    not_run: "Verify not run",
    not_configured: "Verify not configured: nothing proves this node works",
};

export function evidenceSummary(s: LedgerSummary | undefined): string {
    if (!s) return "";
    const parts: string[] = [];
    if (s.open_findings.length) parts.push(`${s.open_findings.length} open finding${s.open_findings.length === 1 ? "" : "s"}`);
    if (s.open_decisions.length) parts.push(`${s.open_decisions.length} open decision${s.open_decisions.length === 1 ? "" : "s"}`);
    parts.push(s.approved ? "approved" : s.latest_review ? `review: ${s.latest_review.verdict}` : "no review");
    parts.push(VERIFY_LABEL[s.verify_state].split(":")[0]);
    return parts.join(" · ");
}

// Evidence lines (GET /nodes/{id}/readiness). Each state is spelled out as text: a line nobody
// recorded is "missing", never blank, and a stale line says so beside its state.
export const LINE_STATE_LABEL: Record<ReadinessState, string> = {
    pass: "passed",
    fail: "failed",
    not_configured: "not configured",
    not_runnable: "could not run",
    missing: "missing",
};

const LINE_KIND_LABEL: Record<string, string> = {
    scope: "Scope",
    deliverables: "Deliverables",
    drift: "Drift",
    verify: "Verify",
    edge: "Dependent",
    review: "Review",
    claim: "Claim",
    request: "Request to",
    contract: "Contract",
    merge: "Merge",
};

export function lineTitle(l: ReadinessLine): string {
    const kind = LINE_KIND_LABEL[l.kind] ?? l.kind;
    return l.name ? `${kind} ${l.name}` : kind;
}

// The age note for a line: "stale: why", "unbound", or the acknowledgement that covers it.
export function lineAgeNote(l: ReadinessLine): string {
    const parts: string[] = [];
    if (l.commit) parts.push(`at ${l.commit.slice(0, 7)}${l.dirty ? " (uncommitted changes)" : ""}`);
    if (l.stale) parts.push(`stale: ${l.stale_reason ?? "files changed since"}`);
    else if (l.age_unknown) parts.push(`age unknown: ${l.stale_reason ?? "could not be judged"}`);
    else if (l.unbound) parts.push("no commit recorded, so its age is unknown");
    if (l.acknowledged) {
        const who = l.acknowledged.by ? ` (${l.acknowledged.by})` : "";
        // The server hides "stale" while an acknowledgement covers it, so both together mean the
        // scope changed again after it was made.
        parts.push(l.stale ? `earlier acknowledgement, scope changed since: ${l.acknowledged.reason}${who}` : `acknowledged: ${l.acknowledged.reason}${who}`);
    }
    return parts.join(" · ");
}

// Lines the node panel shows as observations: the ones with a recorded source. Findings, decisions
// and text sync have their own detail above.
export function observedLines(r: Readiness | undefined): ReadinessLine[] {
    if (!r) return [];
    return r.lines.filter((l) => !["findings", "decisions", "text_sync"].includes(l.kind));
}

// A line can be acknowledged only for staleness: a failure or a missing line stays unmet.
export function canAcknowledge(l: ReadinessLine): boolean {
    return !!l.stale && !!l.record_id;
}

// Who wrote a record: "agent-a (implementer)". Empty when it carries neither.
export function actorLabel(r: Pick<LedgerRecord, "actor" | "role" | "by">): string {
    const who = r.actor || r.by || "";
    if (who && r.role) return `${who} (${r.role})`;
    return who || r.role || "";
}

// A pass an agent posted itself. It is shown, but counts for the architect only when ambit or CI
// recorded the same check; the label says which case it is.
export function selfReportedNote(l: Pick<ReadinessLine, "self_reported" | "corroborated">): string {
    if (!l.self_reported) return "";
    return l.corroborated ? "self-reported, confirmed by ambit or CI" : "self-reported, not yet confirmed by ambit or CI";
}

export type ReportView = { record: LedgerRecord; promotedTo?: string };

// The node's reports, newest first, each with the path it was promoted to (if any).
export function reportsOf(records: LedgerRecord[]): ReportView[] {
    const promoted = new Map<string, string>();
    for (const r of records) if (r.kind === "promotion" && r.ref && r.paths?.[0]) promoted.set(r.ref, r.paths[0]);
    return records
        .filter((r) => r.kind === "report")
        .reverse()
        .map((record) => ({ record, promotedTo: promoted.get(record.id) }));
}

// Change requests aimed at a node (they sit in its ledger), newest last, with the latest status
// folded in. Declined and done ones stay in the list, marked closed.
export function requestsOf(records: LedgerRecord[]): RequestView[] {
    const byId = new Map<string, RequestView>();
    for (const r of records) {
        if (r.kind === "change_request") {
            byId.set(r.id, { id: r.id, from: r.from ?? "", to: r.to ?? "", text: r.text ?? "", paths: r.paths, blocks_source: r.blocks_source, at: r.at, actor: r.actor, status: "open" });
        } else if (r.kind === "request_status" && r.ref) {
            const v = byId.get(r.ref);
            if (v) {
                v.status = (r.status as RequestStatus) ?? v.status;
                v.reason = r.reason;
                if (r.commit) v.commit = r.commit;
            }
        }
    }
    return [...byId.values()];
}

export function requestIsClosed(v: Pick<RequestView, "status">): boolean {
    return v.status === "done" || v.status === "declined";
}

// What a contract line says: confirmed in code, intended (not yet), or stale since the commit.
export function contractNote(l: Pick<ReadinessLine, "detail" | "stale" | "commit">): string {
    if (l.detail === "intended") return "intended, not yet in code";
    if (l.stale) return `confirmed at ${(l.commit ?? "").slice(0, 7)}, files in scope changed since`;
    return `confirmed in code${l.commit ? ` at ${l.commit.slice(0, 7)}` : ""}`;
}
