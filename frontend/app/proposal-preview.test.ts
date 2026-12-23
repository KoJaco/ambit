import { describe, expect, it } from "vitest";
import type { OpDiff, ProposalDiff } from "./api";
import { previewTarget } from "./proposal-preview";

const op = (o: Partial<OpDiff>): OpDiff => ({ index: 0, op: "update_node", node_id: "a", status: "pending", stale: false, current: null, proposed: null, relationship: null, current_relationship: null, ...o });
const diff = (operations: OpDiff[]): ProposalDiff => ({ proposal_id: "p", created_at: "", source: "t", operations });
const snap = (parent_id?: string) => ({ id: "a", name: "A", type: "", status: "draft", parent_id, implementation: [], scope: [], protected: false, markdown: "" }) as OpDiff["current"];

describe("previewTarget", () => {
    it("goes to the level of the first pending node change", () => {
        expect(previewTarget(diff([op({ status: "accepted", current: snap("x") }), op({ current: snap("walkflow") })]))).toEqual({ kind: "level", parentId: "walkflow" });
    });
    it("uses the proposed parent for a new node and the root for none", () => {
        expect(previewTarget(diff([op({ op: "create_node", proposed: snap(undefined) })]))).toEqual({ kind: "level", parentId: null });
    });
    it("looks up the start node of a connection", () => {
        expect(previewTarget(diff([op({ op: "set_relationship", relationship: { from: "end-user", to: "x", label: "", kind: "" } })]))).toEqual({ kind: "node", id: "end-user" });
    });
    it("has nowhere to go when nothing is pending or the change is project-wide", () => {
        expect(previewTarget(diff([op({ status: "rejected" })]))).toBeNull();
        expect(previewTarget(diff([op({ op: "set_constraints" })]))).toBeNull();
        expect(previewTarget(undefined)).toBeNull();
    });
});
