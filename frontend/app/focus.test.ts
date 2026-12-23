import { describe, expect, it } from "vitest";
import { focusSets } from "./focus";

const edges = [
    { id: "e1", source: "a", target: "b" },
    { id: "e2", source: "c", target: "d" },
    { id: "e3", source: "b", target: "m" },
];
const parents = new Map<string, string | undefined>([
    ["a", undefined],
    ["b", undefined],
    ["c", undefined],
    ["d", undefined],
    ["g", undefined],
    ["m", "g"],
]);

describe("focusSets", () => {
    it("does nothing without a selection", () => {
        expect(focusSets([], edges, parents)).toBeNull();
    });

    it("keeps the selection, its neighbours and the edges between them", () => {
        const sets = focusSets(["a"], edges, parents)!;
        expect([...sets.nodes].sort()).toEqual(["a", "b"]);
        expect([...sets.edges]).toEqual(["e1"]);
    });

    it("keeps the group that holds a neighbour", () => {
        const sets = focusSets(["b"], edges, parents)!;
        expect(sets.nodes.has("m")).toBe(true);
        expect(sets.nodes.has("g")).toBe(true);
        expect(sets.edges.has("e2")).toBe(false);
    });

    it("lights the stubs that stand for the selected node, and the nodes they sit beside", () => {
        const stubEdges = [{ id: "s1", source: "a", target: "stub-hub" }, { id: "s2", source: "stub-other", target: "c" }];
        const sets = focusSets(["hub"], stubEdges, new Map(), new Map([["stub-hub", "hub"], ["stub-other", "elsewhere"]]))!;
        expect(sets.edges.has("s1")).toBe(true);
        expect(sets.nodes.has("stub-hub") && sets.nodes.has("a")).toBe(true);
        expect(sets.edges.has("s2")).toBe(false);
    });

    it("treats the members of a selected group as selected", () => {
        const sets = focusSets(["g"], edges, parents)!;
        expect(sets.edges.has("e3")).toBe(true);
        expect(sets.nodes.has("b")).toBe(true);
    });
});
