import type { LedgerSummary, VerifyState } from "./api";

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

// True when the ledger holds a blocker finding or an open decision, two of the reasons the server's
// done gate refuses (it also needs an approve review and passing verify evidence: ask GET /findings).
export function hasDoneBlockers(s: LedgerSummary | undefined): boolean {
    if (!s) return false;
    return s.open_findings.some((f) => f.severity === "blocker") || s.open_decisions.length > 0;
}
