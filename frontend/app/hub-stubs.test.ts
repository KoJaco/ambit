import { describe, expect, it } from "vitest";
import type { Crossing, Relationship, Summary } from "./api";
import { applyHubStubs, findHubs } from "./hub-stubs";

const rel = (id: string, from: string, to: string): Relationship => ({ id, from, to, label: id, kind: "data", drillable: true });
const child = (id: string) => ({ id, name: id.toUpperCase() }) as Summary;

describe("hub stubs", () => {
    const rels = [rel("r1", "a", "hub"), rel("r2", "b", "hub"), rel("r3", "hub", "c"), rel("r4", "d", "hub"), rel("r5", "a", "b")];

    it("finds nodes linked to enough distinct others", () => {
        expect([...findHubs(rels)]).toEqual(["hub"]);
        expect(findHubs(rels, 5).size).toBe(0);
    });

    it("turns hub edges into stubs on the other node and keeps the rest", () => {
        const level = { children: ["a", "b", "c", "d", "hub"].map(child), relationships: rels, crossings: [] as Crossing[] };
        const out = applyHubStubs(level, new Set(["hub"]));
        expect(out.relationships.map((r) => r.id)).toEqual(["r5"]);
        expect(out.crossings).toHaveLength(4);
        expect(out.crossings.find((c) => c.node_id === "a")).toMatchObject({ direction: "out", other_id: "hub", label: "HUB" });
        expect(out.crossings.find((c) => c.node_id === "c")).toMatchObject({ direction: "in", other_id: "hub" });
    });

    it("leaves the level alone with no hubs, and keeps edges between two hubs", () => {
        const level = { children: [], relationships: rels, crossings: [] };
        expect(applyHubStubs(level, new Set())).toBe(level);
        const both = { children: [], relationships: [rel("x", "h1", "h2")], crossings: [] };
        expect(applyHubStubs(both, new Set(["h1", "h2"])).relationships).toHaveLength(1);
    });
});
