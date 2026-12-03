import { describe, expect, it } from "vitest";
import type { LedgerSummary } from "./api";
import { evidenceSummary, hasDoneBlockers, VERIFY_LABEL } from "./evidence";

const base: LedgerSummary = { node_id: "n", open_findings: [], open_decisions: [], approved: false, latest_verify: [], verify_state: "not_configured", overrides: 0 };

describe("evidence", () => {
    it("states missing evidence instead of hiding it", () => {
        expect(evidenceSummary(base)).toBe("no review · Verify not configured");
        expect(VERIFY_LABEL.not_run).toMatch(/not run/i);
    });
    it("counts open items", () => {
        const s: LedgerSummary = { ...base, approved: true, verify_state: "pass", open_findings: [{ id: "f", kind: "finding", at: "t", severity: "blocker", current: "open" }] };
        expect(evidenceSummary(s)).toBe("1 open finding · approved · Verified");
        expect(hasDoneBlockers(s)).toBe(true);
    });
    it("a minor finding does not block done", () => {
        const s: LedgerSummary = { ...base, open_findings: [{ id: "f", kind: "finding", at: "t", severity: "minor", current: "open" }] };
        expect(hasDoneBlockers(s)).toBe(false);
    });
});
