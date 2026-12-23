import { describe, expect, it } from "vitest";
import { searchNodes } from "./node-search";

const nodes = [
    { id: "api-db", name: "Database" },
    { id: "api", name: "API" },
    { id: "web", name: "Web app" },
    { id: "billing", name: "Payments API gateway" },
];

describe("searchNodes", () => {
    it("finds a node by its id when the title differs", () => {
        expect(searchNodes(nodes, "api-db")[0]).toMatchObject({ id: "api-db", label: "Database (api-db)" });
    });
    it("ranks an exact id, then prefixes, then word starts, then substrings", () => {
        expect(searchNodes(nodes, "api").map((n) => n.id)).toEqual(["api", "api-db", "billing"]);
        expect(searchNodes(nodes, "ateway").map((n) => n.id)).toEqual(["billing"]);
    });
    it("is case-insensitive and ignores surrounding space", () => {
        expect(searchNodes(nodes, "  WEB ").map((n) => n.id)).toEqual(["web"]);
    });
    it("lists everything for an empty query, capped", () => {
        expect(searchNodes(nodes, "")).toHaveLength(4);
        expect(searchNodes(nodes, "", 2)).toHaveLength(2);
        expect(searchNodes(nodes, "zzz")).toEqual([]);
    });
});
