// Hub stubs (experiment, view only): a node linked to many others at this level is drawn as a small
// "-> Hub" stub beside each node it connects to, instead of one long line to every one of them.
// The model is untouched; this rewrites the level on its way to the canvas, so switching it off
// restores the plain drawing.

import type { Crossing, Relationship, Summary } from "./api";
import { relationshipDrillId } from "./api";

// A node is a hub when it touches at least this many distinct other nodes on the level.
export const hubThreshold = 4;

export function findHubs(relationships: Relationship[], threshold = hubThreshold): Set<string> {
    const neighbours = new Map<string, Set<string>>();
    const add = (a: string, b: string) => neighbours.set(a, (neighbours.get(a) ?? new Set()).add(b));
    for (const rel of relationships) {
        add(rel.from, rel.to);
        add(rel.to, rel.from);
    }
    return new Set([...neighbours].filter(([, others]) => others.size >= threshold).map(([id]) => id));
}

// Relationships with a hub at one end (and a non-hub at the other) become crossings on the non-hub
// node; everything else is kept. The stub is named after the hub.
export function applyHubStubs<L extends { children: Summary[]; relationships: Relationship[]; crossings: Crossing[] }>(
    level: L,
    hubs: Set<string>,
): L {
    if (hubs.size === 0) return level;
    const names = new Map(level.children.map((child) => [child.id, child.name ?? child.id]));
    const kept: Relationship[] = [];
    const added: Crossing[] = [];
    for (const rel of level.relationships) {
        const fromHub = hubs.has(rel.from);
        const toHub = hubs.has(rel.to);
        if (fromHub === toHub) {
            kept.push(rel);
            continue;
        }
        const hub = fromHub ? rel.from : rel.to;
        const drill = relationshipDrillId(rel);
        added.push({
            node_id: fromHub ? rel.to : rel.from,
            direction: fromHub ? "in" : "out",
            label: names.get(hub) ?? hub,
            kind: rel.kind,
            other_id: hub,
            relationship_id: drill,
            drillable: Boolean(drill),
        });
    }
    if (added.length === 0) return level;
    return { ...level, relationships: kept, crossings: [...level.crossings, ...added] };
}
