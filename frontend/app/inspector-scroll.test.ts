import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

const inspector = readFileSync(new URL("./components/node-inspector.tsx", import.meta.url), "utf8");

// Header and Save footer stay on screen only if the body is the sole scroll area.
describe("inspector scrolling", () => {
    it("stops the panel itself from scrolling, beating the base overflow-y-auto", () => {
        expect(inspector).toContain('label="Inspector" className="!overflow-hidden"');
    });
    it("positions the body so absolute children (sr-only text) scroll inside it", () => {
        expect(inspector).toMatch(/className="relative flex min-h-0 flex-1 [^"]*overflow-y-auto/);
    });
});
