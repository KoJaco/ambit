import { describe, expect, it } from "vitest";
import type { BuildItem, LedgerDecision, LedgerFinding } from "./api";
import { blockingText, agentFindings, agentPrompt, buildInbox, isGateRefusal, labelWithId, parseRefusal, readyToMarkDone } from "./inbox";

function item(over: Partial<BuildItem> & { id: string }): BuildItem {
    return { name: over.id.toUpperCase(), status: "in_progress", done: false, wave: 1, class: "agent-parallel", depends_on: [], blocked_by: [], blocks_count: 0, ...over };
}
const finding = (id: string, node: string, severity: LedgerFinding["severity"]): LedgerFinding => ({ id, kind: "finding", node_id: node, at: "t", severity, text: id, current: "open" });
const decision = (id: string, affects: string[]): LedgerDecision => ({ id, kind: "decision", at: "t", question: id, affects, answered: false });

describe("buildInbox", () => {
    const plan = {
        order: [
            item({ id: "a", blocks_count: 4, status: "needs_review" }),
            item({ id: "b", blocks_count: 1, human_gates: [{ index: 0, kind: "credential", cleared: false }, { index: 1, kind: "phone", cleared: true }] }),
            item({ id: "c", blocks_count: 0, done: true, human_gates: [{ index: 0, kind: "install", cleared: false }] }),
        ],
    };

    it("orders by how many nodes a row holds up, then kind, then severity", () => {
        const rows = buildInbox({ plan, findings: [finding("f-minor", "b", "minor"), finding("f-block", "b", "blocker")], decisions: [decision("d1", ["b"])] });
        expect(rows.map((r) => r.key)).toEqual(["review:a", "d1", "f-block", "f-minor", "gate:b:0"]);
    });

    it("skips cleared gates and gates on done nodes", () => {
        const keys = buildInbox({ plan, findings: [], decisions: [] }).map((r) => r.key);
        expect(keys).not.toContain("gate:b:1");
        expect(keys).not.toContain("gate:c:0");
    });

    it("falls back to the id when a node is not in the plan", () => {
        const [row] = buildInbox({ plan: null, findings: [finding("f", "ghost", "major")], decisions: [] });
        expect(row).toMatchObject({ nodeName: "ghost", blocks: 0 });
    });

    it("labels a project-wide decision", () => {
        const [row] = buildInbox({ plan: null, findings: [], decisions: [{ ...decision("d", []), node_id: undefined }] });
        expect(row).toMatchObject({ kind: "decision", nodeName: "Project" });
    });
});

describe("helpers", () => {
    it("blockingText", () => {
        expect(blockingText(0)).toBe("");
        expect(blockingText(1)).toBe("blocking 1 node");
        expect(blockingText(3)).toBe("blocking 3 nodes");
    });
    it("labelWithId shows the id beside a different name", () => {
        expect(labelWithId("Payments", "pay-svc")).toBe("Payments (pay-svc)");
        expect(labelWithId("pay-svc", "pay-svc")).toBe("pay-svc");
    });
    it("readyToMarkDone follows the server's done blockers, not a client copy of the gate", () => {
        const plan = { order: [item({ id: "a", status: "needs_review" }), item({ id: "b", status: "needs_review" })] };
        const rows = buildInbox({ plan, findings: [], decisions: [], doneBlockers: { a: ["review is required and the latest review is not an approve"] } });
        expect(readyToMarkDone(rows)).toEqual(["b"]);
        expect(rows.find((r) => r.key === "review:a")).toMatchObject({ blockers: [expect.stringContaining("review is required")] });
    });
    it("text out of date with the design is its own row, after findings", () => {
        const plan = { order: [item({ id: "a", blocks_count: 2 })] };
        const rows = buildInbox({ plan, findings: [finding("f", "a", "minor")], decisions: [], textStale: { a: ["rec1"] } });
        expect(rows.map((r) => r.kind)).toEqual(["finding", "sync"]);
        expect(rows[1]).toMatchObject({ nodeName: "A", recordIds: ["rec1"] });
    });
    it("a done node is never a review row", () => {
        const plan = { order: [item({ id: "a", status: "needs_review", done: true })] };
        expect(buildInbox({ plan, findings: [], decisions: [] })).toEqual([]);
    });
    it("a decision counts its own node and every affected node", () => {
        const plan = { order: [item({ id: "a", blocks_count: 2 }), item({ id: "b", blocks_count: 5 })] };
        const [row] = buildInbox({ plan, findings: [], decisions: [{ ...decision("d", ["b"]), node_id: "a" }] });
        expect(row).toMatchObject({ nodeId: "a", blocks: 5 });
    });
    it("labelWithId has no empty parentheses for a project-wide row", () => {
        expect(labelWithId("Project", "")).toBe("Project");
    });
    it("parseRefusal splits the reasons from the override prompt", () => {
        expect(parseRefusal('ledger gate: node "api" cannot be done: verify evidence is fail; open blocker finding x; pass override with a reason to record it and proceed')).toEqual({
            reasons: ["verify evidence is fail", "open blocker finding x"],
            override: true,
        });
        const real = "verify evidence is not_run (every verify command needs a passing verify_run; run run_verify)";
        expect(parseRefusal(`ledger gate: node "api" cannot be done: ${real}; pass override with a reason to record it and proceed`)?.reasons).toEqual([real]);
        expect(parseRefusal('completion policy: node "a" cannot be done: a gate is open')).toEqual({ reasons: ["a gate is open"], override: false });
        expect(parseRefusal("request failed (500)")).toBeNull();
    });
    it("isGateRefusal tells a refused done from other errors", () => {
        expect(isGateRefusal('ledger gate: node "a" cannot be done: open blocker finding x')).toBe(true);
        expect(isGateRefusal("request failed (500)")).toBe(false);
    });
});

describe("agent hand-off", () => {
    const mine = finding("f-mine", "a", "blocker");
    const theirs = { ...finding("f-agent", "a", "minor"), assignee: "agent" };

    it("does not count a handed-off finding as waiting on you", () => {
        expect(buildInbox({ plan: null, findings: [mine, theirs], decisions: [] }).map((r) => r.key)).toEqual(["f-mine"]);
        expect(agentFindings([mine, theirs]).map((f) => f.id)).toEqual(["f-agent"]);
    });
    it("writes a prompt naming the finding, node and tool", () => {
        const text = agentPrompt(theirs);
        for (const part of ["f-agent", "node a", "get_node_round", "resolve_finding", "reason"]) expect(text).toContain(part);
    });
});
