import { describe, expect, it } from "vitest";
import type { InboxRow } from "./api";
import { ageText, agentPrompt, agentRows, blockingText, humanRows, isGateRefusal, labelWithId, parseRefusal, readyToMarkDone } from "./inbox";

const row = (over: Partial<InboxRow> & { key: string }): InboxRow => ({ kind: "finding", assignee: "human", blocks_count: 0, text: over.key, ...over });

describe("inbox rows from the server", () => {
    const rows = [row({ key: "f1" }), row({ key: "f2", assignee: "agent", finding: { id: "f2", kind: "finding", node_id: "a", at: "t", current: "open" } }), row({ key: "p1", kind: "proposal" })];

    it("keeps the server's order and splits out what is with an agent", () => {
        expect(humanRows(rows).map((r) => r.key)).toEqual(["f1", "p1"]);
        expect(agentRows(rows).map((r) => r.key)).toEqual(["f2"]);
    });
    it("readyToMarkDone follows the server's done blockers", () => {
        const review = [
            row({ key: "review:a", kind: "review", node_id: "a", blockers: ["review is required and the latest review is not an approve"] }),
            row({ key: "review:b", kind: "review", node_id: "b" }),
            row({ key: "f", node_id: "c" }),
        ];
        expect(readyToMarkDone(review)).toEqual(["b"]);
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
        expect(labelWithId("Project", "")).toBe("Project");
        expect(labelWithId(undefined, "x")).toBe("x");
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
    it("ageText", () => {
        const now = Date.parse("2026-12-23T12:00:00Z");
        expect(ageText("2026-12-23T11:59:50Z", now)).toBe("just now");
        expect(ageText("2026-12-23T11:00:00Z", now)).toBe("1 hour ago");
        expect(ageText("2026-12-20T12:00:00Z", now)).toBe("3 days ago");
        expect(ageText(undefined, now)).toBe("");
        expect(ageText("nope", now)).toBe("");
    });
});

describe("agent hand-off", () => {
    it("writes a prompt naming the finding, node, tool and the way back", () => {
        const text = agentPrompt({ id: "f-agent", node_id: "a" });
        for (const part of ["f-agent", "node a", "get_node_round", "resolve_finding", "reason", "needs_owner"]) expect(text).toContain(part);
    });
});
