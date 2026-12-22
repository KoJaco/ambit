import { describe, expect, it } from "vitest";
import { nextTab } from "./sidebar-tabs";

const both = ["nodes", "parts"] as const;
describe("nextTab", () => {
    it("moves and wraps with arrows", () => {
        expect(nextTab("nodes", "ArrowRight", [...both])).toBe("parts");
        expect(nextTab("parts", "ArrowRight", [...both])).toBe("nodes");
        expect(nextTab("nodes", "ArrowLeft", [...both])).toBe("parts");
    });
    it("supports Home and End and ignores other keys", () => {
        expect(nextTab("parts", "Home", [...both])).toBe("nodes");
        expect(nextTab("nodes", "End", [...both])).toBe("parts");
        expect(nextTab("nodes", "a", [...both])).toBeNull();
    });
});

describe("nextTab with other tab ids", () => {
    it("moves between wave numbers", () => {
        expect(nextTab(1, "ArrowRight", [0, 1, 4])).toBe(4);
        expect(nextTab(0, "ArrowLeft", [0, 1, 4])).toBe(4);
    });
});
