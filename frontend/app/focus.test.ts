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

    it("treats the members of a selected group as selected", () => {
        const sets = focusSets(["g"], edges, parents)!;
        expect(sets.edges.has("e3")).toBe(true);
        expect(sets.nodes.has("b")).toBe(true);
    });
});
