import { describe, expect, it } from "vitest";
import { digestSummary, addMarker, entryMarker, entryViews, opText, parseMarkers, ruleLabel, shortProposalId, splitSeen, totals } from "./audit-digest";
import { autoAcceptCanToggle, autoAcceptHint, autoAcceptStatus } from "./auto-accept";

describe("audit digest", () => {
    it("shortens ids and summarizes counts", () => {
        expect(shortProposalId("abcdef123456")).toBe("abcdef12");
        expect(shortProposalId("abc")).toBe("abc");
        expect(digestSummary({ proposals: 1, ops: 1 })).toBe("1 proposal accepted automatically, 1 change.");
        expect(digestSummary({ proposals: 2, ops: 5 })).toBe("2 proposals accepted automatically, 5 changes.");
    });
    it("builds entry views newest first", () => {
        const now = new Date("2026-03-10T12:00:00Z");
        const views = entryViews(
            [
                { ts: "2026-03-10T09:00:00Z", proposal_id: "old11111xyz", actor: "architect-agent", ops: [] },
                { ts: "2026-03-10T11:55:00Z", proposal_id: "new22222xyz", actor: "human", ops: [{ index: 0, op: "update_node", node: "api", rule: "spec-text", diff_summary: "spec edited" }] },
            ],
            now,
        );
        expect(views.map((v) => v.shortId)).toEqual(["new22222", "old11111"]);
        expect(views[0].age).toBe("5 min ago");
        expect(views[0].actor).toBe("Human");
        expect(views[0].ops[0].text).toBe("update_node api: spec edited");
        expect(entryViews(undefined)).toEqual([]);
    });
    it("formats ops and rules", () => {
        expect(opText({ op: "add_node", node: "", diff_summary: "" })).toBe("add_node");
        expect(ruleLabel("human")).toBe("human accept");
        expect(ruleLabel("spec-text")).toBe("spec-text");
    });
});

describe("auto-accept copy", () => {
    const base = { auto_accept: true, stage: "design", effective: false };
    it("only toggles in build", () => {
        expect(autoAcceptCanToggle(null)).toBe(false);
        expect(autoAcceptCanToggle(base)).toBe(false);
        expect(autoAcceptCanToggle({ ...base, stage: "build" })).toBe(true);
    });
    it("shows status with reason and a hint outside build", () => {
        expect(autoAcceptStatus({ ...base, reason: "stage is design" })).toContain("Not active: The current stage is design.");
        expect(autoAcceptStatus({ ...base, stage: "build", effective: true })).toBe("Active");
        expect(autoAcceptHint(base)).toContain("design");
        expect(autoAcceptHint({ ...base, stage: "build" })).toBe("");
    });
});

describe("seen auto-accepts", () => {
    const op = { index: 0, op: "update_node", node: "api", rule: "spec-text", diff_summary: "" };
    const entry = (id: string) => ({ ts: `2026-03-10T09:00:0${id}Z`, proposal_id: id, actor: "architect-agent" as const, ops: [op] });
    const log = [entry("1"), entry("2"), entry("3")];

    it("everything is unseen without a marker, or with another project's", () => {
        expect(splitSeen(log, []).unseen).toHaveLength(3);
        expect(splitSeen(log, ["other@2030-01-01T00:00:00Z"]).unseen).toHaveLength(3);
    });
    it("splits after the newest seen entry", () => {
        const { seen, unseen } = splitSeen(log, [entryMarker(log[0]), entryMarker(log[1])]);
        expect(seen.map((e) => e.proposal_id)).toEqual(["1", "2"]);
        expect(unseen.map((e) => e.proposal_id)).toEqual(["3"]);
    });
    it("keeps a bounded, de-duplicated marker list", () => {
        expect(addMarker(["a", "b"], "a")).toEqual(["b", "a"]);
        const many = Array.from({ length: 60 }, (_, i) => String(i)).reduce(addMarker, [] as string[]);
        expect(many).toHaveLength(50);
        expect(many.at(-1)).toBe("59");
    });
    it("ignores bad stored values", () => {
        expect(parseMarkers(null)).toEqual([]);
        expect(parseMarkers("nope")).toEqual([]);
        expect(parseMarkers('{"a":1}')).toEqual([]);
        expect(parseMarkers('["x",2]')).toEqual(["x"]);
    });
    it("totals proposals and changes", () => {
        expect(totals(log)).toEqual({ proposals: 3, ops: 3 });
    });
});
