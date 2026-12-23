import { describe, expect, it } from "vitest";
import type { LedgerRecord, LedgerSummary } from "./api";
import { contractNote, requestIsClosed, requestsOf, actorLabel, reportsOf, selfReportedNote, LINE_STATE_LABEL, VERIFY_LABEL, canAcknowledge, evidenceSummary, lineAgeNote, lineTitle, observedLines } from "./evidence";

const base: LedgerSummary = { node_id: "n", open_findings: [], open_decisions: [], approved: false, latest_verify: [], verify_state: "not_configured", overrides: 0 };

describe("evidence", () => {
    it("states missing evidence instead of hiding it", () => {
        expect(evidenceSummary(base)).toBe("no review · Verify not configured");
        expect(VERIFY_LABEL.not_run).toMatch(/not run/i);
    });
    it("counts open items", () => {
        const s: LedgerSummary = { ...base, approved: true, verify_state: "pass", open_findings: [{ id: "f", kind: "finding", at: "t", severity: "blocker", current: "open" }] };
        expect(evidenceSummary(s)).toBe("1 open finding · approved · Verified");
    });
});

describe("readiness lines", () => {
    const base = { kind: "verify", name: "go test ./...", state: "pass" as const, record_id: "r1", commit: "0123456789abcdef" };
    it("says a missing line is missing and a stale one is stale, with why", () => {
        expect(LINE_STATE_LABEL.missing).toBe("missing");
        expect(lineAgeNote({ ...base, stale: true, stale_reason: "changed since: svc/a.go" })).toBe("at 0123456 · stale: changed since: svc/a.go");
    });
    it("marks an uncommitted observation and an unbound one", () => {
        expect(lineAgeNote({ ...base, dirty: true })).toContain("uncommitted changes");
        expect(lineAgeNote({ kind: "verify", state: "pass", unbound: true })).toBe("no commit recorded, so its age is unknown");
    });
    it("shows the acknowledgement beside the line", () => {
        expect(lineAgeNote({ ...base, acknowledged: { id: "a", reason: "only a new file", by: "ui" } })).toContain("acknowledged: only a new file (ui)");
    });
    it("lets only stale, unacknowledged lines be acknowledged", () => {
        expect(canAcknowledge({ ...base, stale: true })).toBe(true);
        expect(canAcknowledge({ ...base, state: "fail" })).toBe(false);
        // Once the scope changes again the line is stale with its old acknowledgement: it can be re-acknowledged.
        expect(canAcknowledge({ ...base, stale: true, acknowledged: { id: "a", reason: "r" } })).toBe(true);
        expect(lineAgeNote({ ...base, stale: true, stale_reason: "differs now: a.go", acknowledged: { id: "a", reason: "r" } })).toContain("earlier acknowledgement, scope changed since: r");
        expect(lineAgeNote({ kind: "scope", state: "pass", commit: "0123456789", age_unknown: true, stale_reason: "no scope globs" })).toContain("age unknown: no scope globs");
        expect(canAcknowledge({ kind: "scope", state: "missing", stale: true })).toBe(false);
    });
    it("names lines and leaves findings and decisions to their own detail", () => {
        expect(lineTitle({ kind: "verify", name: "make test", state: "pass" })).toBe("Verify make test");
        expect(lineTitle({ kind: "edge", name: "web", state: "pass" })).toBe("Dependent web");
        const r = { node_id: "n", lines: [{ kind: "scope", state: "pass" as const }, { kind: "findings", state: "pass" as const }, { kind: "decisions", state: "pass" as const }, { kind: "text_sync", state: "fail" as const }], unmet: [], done_blockers: [], warnings: [], may_set: { agent_may_complete: true, review_required: false, finish_status: "done" } };
        expect(observedLines(r).map((l) => l.kind)).toEqual(["scope"]);
        expect(observedLines(undefined)).toEqual([]);
    });
});

describe("stage 31 labels", () => {
    it("names the actor and role", () => {
        expect(actorLabel({ actor: "agent-a", role: "implementer" })).toBe("agent-a (implementer)");
        expect(actorLabel({ by: "ui" })).toBe("ui");
        expect(actorLabel({})).toBe("");
    });
    it("labels self-reported evidence and whether ambit or CI agrees", () => {
        expect(selfReportedNote({})).toBe("");
        expect(selfReportedNote({ self_reported: true })).toMatch(/not yet confirmed/);
        expect(selfReportedNote({ self_reported: true, corroborated: true })).toMatch(/confirmed by ambit or CI/);
    });
    it("pairs reports with their promotion, newest first", () => {
        const recs = [
            { id: "r1", kind: "report", at: "1", title: "A" },
            { id: "r2", kind: "report", at: "2", title: "B" },
            { id: "p1", kind: "promotion", at: "3", ref: "r1", paths: ["docs/a.md"] },
        ] as LedgerRecord[];
        const out = reportsOf(recs);
        expect(out.map((v) => v.record.id)).toEqual(["r2", "r1"]);
        expect(out[1].promotedTo).toBe("docs/a.md");
        expect(out[0].promotedTo).toBeUndefined();
    });
});

describe("stage 32 helpers", () => {
    it("folds request status into the request", () => {
        const recs = [
            { id: "q1", kind: "change_request", at: "1", from: "a", to: "b", text: "export Sign", blocks_source: true },
            { id: "s1", kind: "request_status", at: "2", ref: "q1", status: "accepted" },
            { id: "s2", kind: "request_status", at: "3", ref: "q1", status: "done", commit: "abc1234" },
            { id: "q2", kind: "change_request", at: "4", from: "a", to: "b", text: "other" },
        ] as LedgerRecord[];
        const out = requestsOf(recs);
        expect(out.map((v) => [v.id, v.status])).toEqual([["q1", "done"], ["q2", "open"]]);
        expect(out[0].commit).toBe("abc1234");
        expect(requestIsClosed(out[0])).toBe(true);
        expect(requestIsClosed(out[1])).toBe(false);
    });
    it("words the contract state", () => {
        expect(contractNote({ detail: "intended" })).toBe("intended, not yet in code");
        expect(contractNote({ detail: "confirmed", commit: "0123456789" })).toBe("confirmed in code at 0123456");
        expect(contractNote({ detail: "confirmed", commit: "0123456789", stale: true })).toMatch(/changed since/);
    });
});
