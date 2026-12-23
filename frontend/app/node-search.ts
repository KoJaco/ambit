import { labelWithId } from "./inbox";

export type SearchableNode = { id: string; name: string };
export type SearchHit<T extends SearchableNode = SearchableNode> = T & { label: string };

// Finds nodes by name or id: exact id first, then id or name prefixes, then any substring.
// Case-insensitive; at most `limit` hits, ties in the order given.
export function searchNodes<T extends SearchableNode>(nodes: T[], query: string, limit = 50): SearchHit<T>[] {
    const q = query.trim().toLowerCase();
    const scored: { n: T; score: number; at: number }[] = [];
    nodes.forEach((n, at) => {
        const id = n.id.toLowerCase();
        const name = n.name.toLowerCase();
        let score = -1;
        if (!q) score = 4;
        else if (id === q) score = 0;
        else if (id.startsWith(q) || name.startsWith(q)) score = 1;
        else if (name.split(/[\s\-_/]+/).some((w) => w.startsWith(q))) score = 2;
        else if (id.includes(q) || name.includes(q)) score = 3;
        if (score >= 0) scored.push({ n, score, at });
    });
    scored.sort((a, b) => a.score - b.score || a.at - b.at);
    return scored.slice(0, limit).map(({ n }) => ({ ...n, label: labelWithId(n.name, n.id) }));
}
