// Focus mode: with something selected, the nodes and edges around it stay at full strength and
// the rest of the level fades back. Pure, so it is unit-tested without the canvas.

export type FocusSets = {
    // Nodes kept at full strength: the selection, its members, its neighbours and their ancestors.
    nodes: Set<string>;
    // Edges that touch the selection (or one of its members).
    edges: Set<string>;
};

export function focusSets(
    selected: string[],
    edges: { id: string; source: string; target: string }[],
    parentOf: Map<string, string | undefined>,
    // A stub stands for the node it names (hub stubs): selecting that node lights its stubs too.
    stubFor: Map<string, string> = new Map(),
): FocusSets | null {
    if (selected.length === 0) return null;
    const focus = new Set(selected);
    // Members of a selected open group count as selected.
    let grew = true;
    while (grew) {
        grew = false;
        for (const [id, parent] of parentOf) {
            if (parent && focus.has(parent) && !focus.has(id)) {
                focus.add(id);
                grew = true;
            }
        }
    }
    const nodes = new Set(focus);
    const touching = new Set<string>();
    for (const edge of edges) {
        const standsFor = (id: string) => stubFor.get(id) ?? id;
        if (!focus.has(edge.source) && !focus.has(edge.target) && !focus.has(standsFor(edge.source)) && !focus.has(standsFor(edge.target))) continue;
        touching.add(edge.id);
        nodes.add(edge.source);
        nodes.add(edge.target);
    }
    // A node inside a group needs that group to stay visible too.
    for (const id of [...nodes]) {
        const seen = new Set<string>();
        for (let at = parentOf.get(id); at && !seen.has(at); at = parentOf.get(at)) {
            seen.add(at);
            nodes.add(at);
        }
    }
    return { nodes, edges: touching };
}
