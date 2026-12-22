import type {
    BuildClass,
    BuildItem,
    BuildOrder,
    ExternalItem,
    GateState,
    HumanGateKind,
} from "./api";

export const GATE_KIND_ORDER: HumanGateKind[] = [
    "decision",
    "credential",
    "phone",
    "deploy_approval",
    "install",
];

export const GATE_KIND_LABEL: Record<HumanGateKind, string> = {
    decision: "Decisions",
    credential: "Credentials",
    phone: "Phone",
    deploy_approval: "Deploy approvals",
    install: "Installs",
};

export const CLASS_LABEL: Record<BuildClass, string> = {
    "agent-parallel": "Agent can build",
    "needs-human": "Needs you",
    blocked: "Blocked",
};

export type WaveColumn = {
    wave: number;
    items: BuildItem[];
    doneCount: number;
};

// Groups items by wave number, ascending, keeping build order inside each wave.
export function waveColumns(order: Pick<BuildOrder, "order">): WaveColumn[] {
    const byWave = new Map<number, BuildItem[]>();
    for (const item of order.order) {
        const list = byWave.get(item.wave);
        if (list) list.push(item);
        else byWave.set(item.wave, [item]);
    }
    return [...byWave.keys()]
        .sort((a, b) => a - b)
        .map((wave) => {
            const items = byWave.get(wave)!;
            return {
                wave,
                items,
                doneCount: items.filter((i) => i.done).length,
            };
        });
}

// Waves are numbered from 1 and never renumbered. When the first wave listed is later than 1,
// the earlier ones hold only done or external nodes and are not drawn: say so.
export function earlierWavesNote(columns: Pick<WaveColumn, "wave">[]): string {
    return columns.length > 0 && columns[0].wave + 1 > 1
        ? "Earlier waves are complete."
        : "";
}

// The wave whose tab opens first: the earliest with unfinished work, else the last.
export function defaultWave(columns: WaveColumn[]): number | null {
    return (
        (columns.find((c) => c.doneCount < c.items.length) ?? columns.at(-1))
            ?.wave ?? null
    );
}

// Counts for the whole plan, or for one wave's items. K comes from the server's parallel set
// (ready nodes whose files do not overlap), which can include work already in progress.
export function waveSummary(
    order: Pick<BuildOrder, "startable" | "in_flight" | "parallel_set">,
    items?: BuildItem[],
): string {
    const ids = items ? new Set(items.map((i) => i.id)) : null;
    const count = (list: string[] | undefined) =>
        (list ?? []).filter((id) => !ids || ids.has(id)).length;
    const start = count(order.startable);
    const flight = count(order.in_flight);
    if (start === 0 && flight === 0)
        return "Nothing ready to start or in progress.";
    const parallel = count(order.parallel_set);
    return `${start} can start now, ${flight} in progress. Up to ${parallel} agent${parallel === 1 ? "" : "s"} in parallel.`;
}

export type GateRow = {
    key: string;
    nodeId: string;
    nodeName: string;
    index: number;
    kind: HumanGateKind;
    note?: string;
    cleared: boolean;
    external: boolean;
};

export type GateGroup = {
    kind: HumanGateKind;
    label: string;
    rows: GateRow[];
    remaining: number;
};

function rowsOf(
    id: string,
    name: string,
    gates: GateState[] | undefined,
    external: boolean,
): GateRow[] {
    return (gates ?? []).map((g) => ({
        key: `${id}#${g.index}`,
        nodeId: id,
        nodeName: name,
        index: g.index,
        kind: g.kind,
        note: g.note,
        cleared: g.cleared,
        external,
    }));
}

// Every human gate across buildable nodes and externals, grouped by kind in a fixed order.
// Uncleared gates sort first inside a group so the open work is on top; empty kinds are dropped.
export function groupGates(
    order: Pick<BuildOrder, "order" | "externals">,
): GateGroup[] {
    const rows: GateRow[] = [
        ...order.order.flatMap((i) =>
            rowsOf(i.id, i.name, i.human_gates, false),
        ),
        ...order.externals.flatMap((e) =>
            rowsOf(e.id, e.name, e.human_gates, true),
        ),
    ];
    const groups: GateGroup[] = [];
    for (const kind of GATE_KIND_ORDER) {
        const mine = rows.filter((r) => r.kind === kind);
        if (mine.length === 0) continue;
        const sorted = [
            ...mine.filter((r) => !r.cleared),
            ...mine.filter((r) => r.cleared),
        ];
        groups.push({
            kind,
            label: GATE_KIND_LABEL[kind],
            rows: sorted,
            remaining: mine.filter((r) => !r.cleared).length,
        });
    }
    return groups;
}

// Returns a new order with one gate flipped, for optimistic updates and rollback.
// The class of a node is left to the server: it is re-derived on the next fetch.
export function withGateCleared(
    order: BuildOrder,
    nodeId: string,
    index: number,
    cleared: boolean,
): BuildOrder {
    const flip = (gates: GateState[] | undefined) =>
        gates?.map((g) => (g.index === index ? { ...g, cleared } : g));
    return {
        ...order,
        order: order.order.map((i) =>
            i.id === nodeId ? { ...i, human_gates: flip(i.human_gates) } : i,
        ),
        externals: order.externals.map((e: ExternalItem) =>
            e.id === nodeId ? { ...e, human_gates: flip(e.human_gates) } : e,
        ),
    };
}

export function gateRowLabel(row: GateRow): string {
    return row.note ? `${row.nodeName}: ${row.note}` : row.nodeName;
}

export function remainingGates(groups: GateGroup[]): number {
    return groups.reduce((n, g) => n + g.remaining, 0);
}

export function chipDescription(
    item: BuildItem,
    nameOf: (id: string) => string,
): string {
    const parts = [item.name, `id ${item.id}`, CLASS_LABEL[item.class]];
    if (item.done) parts.push("done");
    else if ((item.blocks_count ?? 0) > 0)
        parts.push(
            `blocking ${item.blocks_count} node${item.blocks_count === 1 ? "" : "s"}`,
        );
    if (item.blocked_by.length)
        parts.push(`blocked by ${item.blocked_by.map(nameOf).join(", ")}`);
    return parts.join(", ");
}
