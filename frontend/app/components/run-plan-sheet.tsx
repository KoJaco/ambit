import {
    useCallback,
    useEffect,
    useId,
    useRef,
    useState,
    type RefObject,
} from "react";
import {
    BotIcon,
    CheckIcon,
    LockIcon,
    UserIcon,
    type LucideIcon,
} from "lucide-react";
import {
    getBuildOrder,
    putGate,
    type BuildClass,
    type BuildItem,
    type BuildOrder,
} from "../api";
import {
    CLASS_LABEL,
    chipDescription,
    defaultWave,
    gateRowLabel,
    groupGates,
    remainingGates,
    waveColumns,
    waveSummary,
    withGateCleared,
    type WaveColumn,
} from "../run-plan";
import { nextTab } from "../sidebar-tabs";
import { blockingText } from "../inbox";
import { Sheet } from "./sheet";
import { NodeRow, SheetCheckbox, SheetSection } from "./sheet-ui";
import { Notice } from "./notice";
import { RefreshButton } from "./refresh-button";

const CLASS_ICON: Record<BuildClass, LucideIcon> = {
    "agent-parallel": BotIcon,
    "needs-human": UserIcon,
    blocked: LockIcon,
};
// Class is carried by the icon and, off the default path, a word; the surface colour repeats it
// but is never the only cue.
const CLASS_SURFACE: Record<BuildClass, string> = {
    "agent-parallel": "border-primary/50 bg-primary/10",
    "needs-human": "border-dashed border-foreground/50 bg-foreground/5",
    blocked: "border-destructive/50 bg-destructive/10",
};

// `state` says in words whether the node can start or is already being worked on.
function Chip({
    item,
    state,
    nameOf,
}: {
    item: BuildItem;
    state: string;
    nameOf: (id: string) => string;
}) {
    const Icon = item.done ? CheckIcon : CLASS_ICON[item.class];
    // The default (an agent can build it, can start now) needs no words: the icon says it.
    const quiet = item.class === "agent-parallel";
    const detail = [
        item.done ? "Done" : quiet ? "" : CLASS_LABEL[item.class],
        item.done || state === "Can start now" ? "" : state,
        item.released && !item.done ? "released by merge" : "",
    ].filter(Boolean);
    const blocks = !item.done && (item.blocks_count ?? 0) > 0 ? blockingText(item.blocks_count ?? 0) : "";
    return (
        <li
            aria-label={[chipDescription(item, nameOf), state].filter(Boolean).join(", ")}
            className={`rounded-[10px] border px-3 py-2 text-sm ${CLASS_SURFACE[item.class]} ${item.done ? "opacity-60" : ""}`}
        >
            <NodeRow
                node={item}
                className={item.done ? "line-through" : ""}
                trailing={<Icon aria-hidden className="size-4 shrink-0 text-foreground/70" />}
            />
            {detail.length > 0 || blocks ? (
                <p className="mt-1 text-xs text-muted-foreground">{[...detail, blocks].filter(Boolean).join(" · ")}</p>
            ) : null}
            {item.blocked_by.length > 0 && !item.done ? (
                <p className="mt-0.5 break-words text-xs">Blocked by: {item.blocked_by.map(nameOf).join(", ")}</p>
            ) : null}
        </li>
    );
}

// One tab per wave (wrapping, so nothing scrolls sideways) and the selected wave's nodes below.
function Waves({
    plan,
    nameOf,
}: {
    plan: BuildOrder;
    nameOf: (id: string) => string;
}) {
    const baseId = useId();
    const [picked, setPicked] = useState<number | null>(null);
    const columns = waveColumns(plan);
    const waves = columns.map((c) => c.wave);
    // The pick survives refetches; it falls back when that wave is gone.
    const current: WaveColumn | undefined =
        columns.find((c) => c.wave === picked) ??
        columns.find((c) => c.wave === defaultWave(columns));
    const stateOf = (item: BuildItem) => {
        if (item.done) return "";
        if (plan.in_flight?.includes(item.id))
            return item.status === "needs_review"
                ? "Awaiting review"
                : "In progress";
        return plan.startable?.includes(item.id) ? "Can start now" : "";
    };
    const tabId = (wave: number) => `${baseId}-tab-${wave}`;

    return (
        <>
            {current ? (
                <p className="text-sm font-medium">
                    All waves: {waveSummary(plan)}
                </p>
            ) : (
                <p className="text-sm text-muted-foreground">
                    No buildable nodes.
                </p>
            )}
            {current ? (
                <>
                    <div
                        role="tablist"
                        aria-label="Waves"
                        className="mt-3 flex flex-wrap gap-1.5"
                    >
                        {columns.map((col) => {
                            const selected = col.wave === current.wave;
                            const complete = col.doneCount === col.items.length;
                            return (
                                <button
                                    key={col.wave}
                                    id={tabId(col.wave)}
                                    type="button"
                                    role="tab"
                                    aria-selected={selected}
                                    aria-controls={`${baseId}-panel`}
                                    tabIndex={selected ? 0 : -1}
                                    onClick={() => setPicked(col.wave)}
                                    onKeyDown={(event) => {
                                        const next = nextTab(
                                            current.wave,
                                            event.key,
                                            waves,
                                        );
                                        if (next === null) return;
                                        event.preventDefault();
                                        setPicked(next);
                                        document
                                            .getElementById(tabId(next))
                                            ?.focus();
                                    }}
                                    className={`inline-flex min-h-7 items-center gap-1.5 rounded-full border px-3 text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring ${selected ? "border-primary bg-primary text-primary-foreground" : "border-border hover:bg-accent"}`}
                                >
                                    {complete ? (
                                        <CheckIcon
                                            aria-hidden
                                            className="size-3.5"
                                        />
                                    ) : null}
                                    Wave {col.wave + 1}
                                    <span className="font-normal">
                                        {col.doneCount}/{col.items.length}
                                        <span className="sr-only"> done</span>
                                    </span>
                                </button>
                            );
                        })}
                    </div>
                    <div
                        role="tabpanel"
                        id={`${baseId}-panel`}
                        aria-labelledby={tabId(current.wave)}
                        className="mt-3"
                    >
                        <ul className="flex flex-col gap-2">
                            {current.items.map((item) => (
                                <Chip
                                    key={item.id}
                                    item={item}
                                    state={stateOf(item)}
                                    nameOf={nameOf}
                                />
                            ))}
                        </ul>
                    </div>
                </>
            ) : null}
            {plan.cycles.length > 0 ? (
                <Notice tone="error" title="Dependency cycles" role="alert">
                    {plan.cycles
                        .map((c) => c.map(nameOf).join(" to "))
                        .join("; ")}
                </Notice>
            ) : null}
            {plan.unordered.length > 0 ? (
                <p className="mt-2 text-xs text-muted-foreground">
                    Not ordered: {plan.unordered.map(nameOf).join(", ")}
                </p>
            ) : null}
        </>
    );
}

// The build plan: the waves, every human gate in one checklist, and the external systems.
// Advisory only; clearing a gate is stored per user and never blocks anything by itself.
export function RunPlanSheet({
    onClose,
    returnFocusRef,
    version = 0,
}: {
    onClose: () => void;
    returnFocusRef?: RefObject<HTMLElement | null>;
    // Bumped on model-changed events so the plan refetches after outside changes.
    version?: number;
}) {
    const titleId = useId();
    const closeRef = useRef<HTMLButtonElement>(null);
    const [plan, setPlan] = useState<BuildOrder | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [gateError, setGateError] = useState("");
    const [loading, setLoading] = useState(true);
    const [reload, setReload] = useState(0);
    const [open, setOpen] = useState({
        waves: true,
        gates: false,
        externals: false,
    });
    const toggleSection = (key: keyof typeof open) =>
        setOpen((o) => ({ ...o, [key]: !o[key] }));
    // Gate writes in flight; a refetch that lands meanwhile must not undo the optimistic state.
    const pending = useRef(0);

    const load = useCallback((signal: AbortSignal) => {
        return getBuildOrder(undefined, signal)
            .then((r) => {
                if (pending.current === 0) setPlan(r);
                setError(null);
                setLoading(false);
            })
            .catch((err) => {
                if (signal.aborted) return;
                setError(
                    err instanceof Error
                        ? err.message
                        : "could not load the run plan",
                );
                setLoading(false);
            });
    }, []);

    useEffect(() => {
        const ac = new AbortController();
        void load(ac.signal);
        return () => ac.abort();
    }, [load, version, reload]);

    async function toggle(nodeId: string, index: number, cleared: boolean) {
        if (!plan) return;
        setGateError("");
        setPlan((p) => (p ? withGateCleared(p, nodeId, index, cleared) : p));
        pending.current++;
        try {
            await putGate(nodeId, index, cleared);
            pending.current--;
            // Clearing a gate can move a node from needs-human to ready; re-derive the plan.
            setReload((n) => n + 1);
        } catch (err) {
            pending.current--;
            setPlan((p) =>
                p ? withGateCleared(p, nodeId, index, !cleared) : p,
            );
            setGateError(
                err instanceof Error ? err.message : "could not save that gate",
            );
        }
    }

    const nameMap = new Map<string, string>();
    for (const i of plan?.order ?? []) nameMap.set(i.id, i.name);
    for (const e of plan?.externals ?? []) nameMap.set(e.id, e.name);
    const nameOf = (id: string) => nameMap.get(id) ?? id;

    const groups = plan ? groupGates(plan) : [];
    const left = remainingGates(groups);

    return (
        <Sheet
            title="Run plan"
            meta={plan ? `${plan.startable?.length ?? 0} can start` : null}
            actions={
                <RefreshButton
                    label="Refresh run plan"
                    onClick={() => setReload((n) => n + 1)}
                />
            }
            closeLabel="Close run plan"
            closeRef={closeRef}
            onClose={onClose}
            returnFocusRef={returnFocusRef}
        >
            <p className="text-sm text-muted-foreground">
    Advisory build order. It never blocks your work.
            </p>
            <p
                role="status"
                aria-live="polite"
                className={
                    plan || error ? "sr-only" : "mt-3 text-sm font-medium"
                }
            >
                {error
                    ? ""
                    : plan
                      ? "Run plan loaded"
                      : loading
                        ? "Loading run plan"
                        : ""}
            </p>
            {error ? (
                <Notice
                    tone="error"
                    title="Could not load the run plan"
                    role="alert"
                >
                    {error}
                </Notice>
            ) : null}

            {plan ? (
                <div
                    className="mt-3 flex flex-col gap-3"
                >
                    <SheetSection
                        title="Waves"
                        id={`${titleId}-waves`}
                        open={open.waves}
                        onToggle={() => toggleSection("waves")}
                    >
                        <Waves plan={plan} nameOf={nameOf} />
                    </SheetSection>

                    <SheetSection
                        title={
                            groups.length
                                ? `Human gates (${left} left)`
                                : "Human gates"
                        }
                        id={`${titleId}-gates`}
                        open={open.gates}
                        onToggle={() => toggleSection("gates")}
                    >
                        {groups.length === 0 ? (
                            <p className="text-sm text-muted-foreground">
                                No human gates in this model.
                            </p>
                        ) : null}
                        <p role="status" aria-live="polite" className="sr-only">
                            {groups.length ? `${left} human gates left` : ""}
                        </p>
                        {gateError ? (
                            <p
                                role="alert"
                                className="mb-2 text-sm text-destructive"
                            >
                                {gateError}
                            </p>
                        ) : null}
                        {groups.map((group) => (
                            <fieldset key={group.kind} className="mb-3 min-w-0">
                                <legend className="mb-1 text-sm font-medium">
                                    {group.label}{" "}
                                    <span className="font-normal text-muted-foreground">
                                        ({group.remaining} left)
                                    </span>
                                </legend>
                                <ul className="flex flex-col gap-1.5 px-1.5 py-1">
                                    {group.rows.map((row) => (
                                        <li key={row.key}>
                                            <label className="flex min-h-6 cursor-pointer items-start gap-2 text-sm">
                                                <SheetCheckbox
                                                    className="mt-0.5"
                                                    checked={row.cleared}
                                                    onChange={(e) =>
                                                        void toggle(
                                                            row.nodeId,
                                                            row.index,
                                                            e.target.checked,
                                                        )
                                                    }
                                                />
                                                <span
                                                    className={`break-words ${row.cleared ? "text-muted-foreground line-through" : ""}`}
                                                >
                                                    {gateRowLabel(row)}
                                                    {row.external
                                                        ? " (external)"
                                                        : ""}
                                                </span>
                                            </label>
                                        </li>
                                    ))}
                                </ul>
                            </fieldset>
                        ))}
                    </SheetSection>

                    <SheetSection
                        title={`Externals (${plan.externals.length})`}
                        id={`${titleId}-externals`}
                        open={open.externals}
                        onToggle={() => toggleSection("externals")}
                    >
                        {plan.externals.length === 0 ? (
                            <p className="text-sm text-muted-foreground">
                                No external systems.
                            </p>
                        ) : (
                            <>
                                <p className="mb-1 text-xs text-muted-foreground">
                                    Not built here and never blocking. Listed so
                                    you know what you depend on.
                                </p>
                                <ul className="flex flex-col gap-1 px-1.5 py-1 text-sm">
                                    {plan.externals.map((e) => (
                                        <li key={e.id} className="break-words">
                                            {e.name}{" "}
                                            <span className="text-xs text-muted-foreground">
                                                ({e.status}, not buildable)
                                            </span>
                                        </li>
                                    ))}
                                </ul>
                            </>
                        )}
                    </SheetSection>
                </div>
            ) : null}
        </Sheet>
    );
}
