import { useEffect, useId, useRef, useState, useSyncExternalStore, type KeyboardEvent } from "react";
import { Link } from "react-router";
import clsx from "clsx";
import { PanelLeftClose, PanelLeftOpen, Plus } from "lucide-react";
import { history } from "../history";
import { createNode as postNode, deleteNode, getLevel, getNode, getParts, getRelationshipLevel, putParts, type ScopeInfo, type SchemaColumn, type Summary } from "../api";
import { AppearanceFields, AppearanceSummary } from "./appearance-editor";
import { CollapsibleSection } from "./collapsible-section";
import { Collapsible } from "./collapsible";
import { filterByIdOrName, groupNodesByType } from "../node-groups";
import { NodeRow } from "./sheet-ui";
import { PartsPanel } from "./parts-panel";
import { partSelection } from "../part-selection";
import { filterRoots } from "../parts-scope";
import { nextTab, type SidebarTab } from "../sidebar-tabs";
import { SCOPE_CHANGED_EVENT } from "../scope-event";
import { Tooltip } from "./tooltip";
import styles from "./Sidebar.module.css";

type CreatePresentation = {
    icon?: string;
    color?: string;
    renderer?: string;
    schema?: SchemaColumn[];
};

export function Sidebar({
    nodeId,
    relationshipId,
    refreshKey,
    onMutated,
}: {
    nodeId?: string;
    relationshipId?: string;
    refreshKey: number;
    onMutated: () => void;
}) {
    const [collapsed, setCollapsed] = useState(false);
    const [roots, setRoots] = useState<Summary[]>([]);
    const [children, setChildren] = useState<Summary[]>([]);
    const [current, setCurrent] = useState<Summary | null>(null);
    const [name, setName] = useState("");
    const [type, setType] = useState("");
    const [presentation, setPresentation] = useState<CreatePresentation>({});
    const [creating, setCreating] = useState(false);
    const [appearanceOpen, setAppearanceOpen] = useState(false);
    const creatorId = useId();
    const nameRef = useRef<HTMLInputElement>(null);
    const newButtonRef = useRef<HTMLButtonElement>(null);
    const [error, setError] = useState<string | null>(null);
    const [tab, setTab] = useState<SidebarTab>("nodes");
    const [scopeInfo, setScopeInfo] = useState<ScopeInfo | null>(null);
    const [scopeVersion, setScopeVersion] = useState(0);
    const nodesTabRef = useRef<HTMLButtonElement>(null);
    const partsTabRef = useRef<HTMLButtonElement>(null);
    const selection = useSyncExternalStore(partSelection.subscribe, partSelection.get, partSelection.getServerSnapshot);
    const partial = scopeInfo?.scope === "partial";
    // A part's roots usually sit below the top level, so they are fetched by id rather than filtered
    // out of the top-level roots (which would leave "None").
    const [partRoots, setPartRoots] = useState<{ key: string; items: Summary[] } | null>(null);
    const activePart = partial ? selection.part : null;
    const partKey = activePart ? activePart.root_node_ids.join("\0") : "";
    useEffect(() => {
        if (!activePart) return;
        const ac = new AbortController();
        const key = partKey;
        Promise.all(activePart.root_node_ids.map((id) => getNode(id, ac.signal).catch(() => null)))
            .then((nodes) => {
                if (ac.signal.aborted) return;
                const items: Summary[] = nodes.flatMap((n) =>
                    n ? [{ id: n.id, name: n.name, type: n.type, status: n.status, protected: n.protected, icon: n.icon, color: n.color }] : [],
                );
                setPartRoots({ key, items });
            })
            .catch(() => undefined);
        return () => ac.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [partKey, refreshKey]);
    const visibleRoots = activePart ? (partRoots?.key === partKey ? partRoots.items : filterRoots(roots, activePart)) : roots;

    useEffect(() => {
        const ac = new AbortController();
        getParts(ac.signal)
            .then((info) => {
                setScopeInfo(info);
                partSelection.sync(info.parts, info.scope === "partial");
            })
            .catch(() => {
                // Older servers have no /parts; behave as a whole model.
            });
        return () => ac.abort();
    }, [refreshKey, scopeVersion]);

    useEffect(() => {
        const bump = () => setScopeVersion((n) => n + 1);
        window.addEventListener(SCOPE_CHANGED_EVENT, bump);
        return () => window.removeEventListener(SCOPE_CHANGED_EVENT, bump);
    }, []);

    function onTabKeyDown(event: KeyboardEvent<HTMLButtonElement>) {
        const next = nextTab<SidebarTab>(tab, event.key, ["nodes", "parts"]);
        if (next === null) return;
        event.preventDefault();
        setTab(next);
        (next === "nodes" ? nodesTabRef : partsTabRef).current?.focus();
    }

    useEffect(() => {
        const ac = new AbortController();
        getLevel(undefined, ac.signal)
            .then((level) => setRoots(level.children ?? []))
            .catch((err: unknown) => {
                if (err instanceof DOMException && err.name === "AbortError") return;
                setError(err instanceof Error ? err.message : "level request failed");
            });
        return () => ac.abort();
    }, [nodeId, refreshKey]);

    useEffect(() => {
        if (relationshipId) {
            const ac = new AbortController();
            getRelationshipLevel(relationshipId, ac.signal)
                .then((level) => {
                    setCurrent({ id: relationshipId, name: level.relationship.label || "Relationship", type: "", status: "", protected: false });
                    setChildren(level.children ?? []);
                })
                .catch((err: unknown) => {
                    if (err instanceof DOMException && err.name === "AbortError") return;
                    setError(err instanceof Error ? err.message : "level request failed");
                });
            return () => ac.abort();
        }
        if (!nodeId) {
            setChildren([]);
            setCurrent(null);
            return;
        }
        const ac = new AbortController();
        getLevel(nodeId, ac.signal)
            .then((level) => {
                setCurrent(level.node);
                setChildren(level.children ?? []);
            })
            .catch((err: unknown) => {
                if (err instanceof DOMException && err.name === "AbortError") return;
                setError(err instanceof Error ? err.message : "level request failed");
            });
        return () => ac.abort();
    }, [nodeId, relationshipId, refreshKey]);

    function resetCreateForm() {
        setName("");
        setType("");
        setPresentation({});
        setAppearanceOpen(false);
    }

    function openCreator() {
        setCreating(true);
        // The region turns visible as it animates in; focus once it can take it.
        window.setTimeout(() => nameRef.current?.focus(), 50);
    }

    function closeCreator() {
        resetCreateForm();
        setError(null);
        setCreating(false);
        newButtonRef.current?.focus();
    }

    async function createNode() {
        if (name.trim() === "") return;
        setError(null);
        const body: Parameters<typeof postNode>[0] = { name, type };
        if (relationshipId) {
            body.relationship_id = relationshipId;
        } else {
            body.parent_id = nodeId ?? "";
        }
        if (presentation.icon !== undefined) {
            body.icon = presentation.icon;
        }
        if (presentation.color !== undefined) {
            body.color = presentation.color;
        }
        if (presentation.renderer !== undefined) {
            body.renderer = presentation.renderer;
        }
        if (presentation.schema !== undefined) {
            body.schema = presentation.schema.filter((row) => row.title.trim() !== "" && row.type.trim() !== "");
        }
        try {
            let created = await postNode(body);
            history.record({
                label: `create ${created.name}`,
                undo: () => deleteNode(created.id),
                redo: async () => {
                    created = await postNode(body);
                },
            });
        } catch (err) {
            setError(err instanceof Error ? err.message : "create failed");
            return;
        }
        resetCreateForm();
        setCreating(false);
        newButtonRef.current?.focus();
        onMutated();
    }

    return (
        <aside
            aria-label="Canvas sidebar"
            className={clsx(
                "pointer-events-auto absolute top-0 left-0 flex flex-col overflow-hidden border border-border bg-card shadow-md",
                collapsed ? "size-10 rounded-full" : "relative max-h-full min-h-[25vh] w-64 rounded-xl"
            )}
        >
            <Tooltip label={collapsed ? "Expand sidebar" : "Collapse sidebar"} prefer="bottom">
                <button
                    type="button"
                    aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
                    aria-expanded={!collapsed}
                    className={clsx(
                        "inline-flex size-8 items-center justify-center rounded-full text-muted-foreground hover:bg-accent hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary",
                        collapsed ? "m-auto" : "absolute top-2 right-2 z-10"
                    )}
                    onClick={() => setCollapsed((value) => !value)}
                >
                    {collapsed ? <PanelLeftOpen className="size-4" aria-hidden /> : <PanelLeftClose className="size-4" aria-hidden />}
                </button>
            </Tooltip>
            {collapsed ? null : (
                <div role="tablist" aria-label="Sidebar view" className="flex shrink-0 gap-1 px-3 pt-3 pr-12">
                    {(["nodes", "parts"] as const).map((id) => (
                        <button
                            key={id}
                            ref={id === "nodes" ? nodesTabRef : partsTabRef}
                            type="button"
                            role="tab"
                            id={`${creatorId}-tab-${id}`}
                            aria-selected={tab === id}
                            // Only the visible panel is rendered, so only the selected tab may point at one.
                            aria-controls={tab === id ? `${creatorId}-panel-${id}` : undefined}
                            tabIndex={tab === id ? 0 : -1}
                            onClick={() => setTab(id)}
                            onKeyDown={onTabKeyDown}
                            className={clsx(
                                "min-h-8 rounded-full px-3 text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring",
                                tab === id ? "bg-primary text-primary-foreground" : "text-foreground hover:bg-accent",
                            )}
                        >
                            {id === "nodes" ? "Nodes" : "Parts"}
                        </button>
                    ))}
                </div>
            )}
            {collapsed ? null : tab === "parts" ? (
                <div
                    role="tabpanel"
                    id={`${creatorId}-panel-parts`}
                    aria-labelledby={`${creatorId}-tab-parts`}
                    className="flex min-h-0 flex-1 flex-col text-sm"
                >
                    {partial && scopeInfo ? (
                        <PartsPanel info={scopeInfo} roots={roots} selectedId={selection.id} onInfo={setScopeInfo} />
                    ) : (
                        <p className="px-3 pt-3 pb-4 text-xs text-muted-foreground">
                            This model covers the whole repository. To work on parts of it, change the model scope in Method.
                        </p>
                    )}
                </div>
            ) : (
                <div
                    role="tabpanel"
                    id={`${creatorId}-panel-nodes`}
                    aria-labelledby={`${creatorId}-tab-nodes`}
                    className={clsx("flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-3 pt-3 pb-4 text-sm", styles.sidebarScroll)}
                >
                    {partial ? (
                        <p className="text-xs text-muted-foreground">
                            This model is scoped to parts. To work on the whole repository, change the model scope in Method.
                        </p>
                    ) : null}
                    <section>
                        <h2 className="mb-1 pr-8 text-xs uppercase tracking-wide text-foreground/60">
                            Roots{partial && selection.part ? ` in ${selection.part.name}` : ""}
                        </h2>
                        <NodeLinks items={visibleRoots} currentId={nodeId} />
                    </section>
                    {nodeId || relationshipId ? (
                        <section aria-label={current?.name ?? nodeId}>
                            <NodeLinks items={children} currentId={nodeId} />
                        </section>
                    ) : null}
                </div>
            )}
            {collapsed || tab === "parts" ? null : (
                <div className="shrink-0 px-3 pt-1 pb-3">
                    <Collapsible open={creating} id={creatorId}>
                        <form
                            className="flex flex-col gap-2 pb-2.5"
                            aria-label="New node"
                            onSubmit={(event) => {
                                event.preventDefault();
                                void createNode();
                            }}
                            onKeyDown={(event) => {
                                if (event.key !== "Escape") return;
                                event.stopPropagation();
                                closeCreator();
                            }}
                        >
                            <input
                                ref={nameRef}
                                aria-label="Name"
                                className="w-full rounded-[10px] border border-transparent bg-accent px-2.5 py-1.5 hover:border-border focus:border-primary focus:bg-card focus:outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
                                placeholder="Name"
                                value={name}
                                onChange={(event) => setName(event.target.value)}
                            />
                            <input
                                aria-label="Type"
                                className="w-full rounded-[10px] border border-transparent bg-accent px-2.5 py-1.5 hover:border-border focus:border-primary focus:bg-card focus:outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
                                placeholder="Type"
                                value={type}
                                onChange={(event) => setType(event.target.value)}
                            />
                            <CollapsibleSection
                                title="Appearance"
                                id={`${creatorId}-appearance`}
                                open={appearanceOpen}
                                onToggle={() => setAppearanceOpen((open) => !open)}
                                maxHeightClass="max-h-[40vh]"
                                summary={<AppearanceSummary type={type} value={presentation} />}
                            >
                                <AppearanceFields
                                    type={type}
                                    value={presentation}
                                    onChange={(next) => setPresentation((prev) => ({ ...prev, ...next }))}
                                    schema={presentation.schema}
                                    onChangeSchema={(rows) => setPresentation((prev) => ({ ...prev, schema: rows }))}
                                />
                            </CollapsibleSection>
                            {error ? <p className="text-xs text-destructive">{error}</p> : null}
                            <div className="flex gap-2">
                                <button
                                    type="submit"
                                    disabled={name.trim() === ""}
                                    className="flex-1 rounded-full bg-primary px-3 py-1.5 text-sm font-medium text-primary-foreground hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-60"
                                >
                                    Create
                                </button>
                                <button
                                    type="button"
                                    className="rounded-full border border-border px-3 py-1.5 text-sm hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                                    onClick={closeCreator}
                                >
                                    Cancel
                                </button>
                            </div>
                        </form>
                    </Collapsible>
                    <button
                        ref={newButtonRef}
                        type="button"
                        aria-expanded={creating}
                        aria-controls={creatorId}
                        className="flex min-h-9 w-full items-center justify-center gap-1.5 rounded-[10px] bg-primary px-3 py-1.5 text-sm font-medium text-primary-foreground hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                        onClick={() => (creating ? closeCreator() : openCreator())}
                    >
                        <Plus className="size-4" aria-hidden />
                        New node
                    </button>
                </div>
            )}
        </aside>
    );
}

function NodeLinks({ items: all, currentId }: { items: Summary[]; currentId?: string }) {
    const [query, setQuery] = useState("");
    if (all.length === 0) return <p className="text-xs text-foreground/50">None</p>;
    const items = filterByIdOrName(all, query);
    return (
        <div className="flex flex-col gap-3">
            {all.length > 6 ? (
                <input
                    type="search"
                    aria-label="Filter nodes by name or id"
                    placeholder="Filter by name or id"
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    className="min-h-8 w-full rounded-[10px] border border-border bg-background px-2 py-1 text-sm focus-visible:outline-2 focus-visible:outline-ring"
                />
            ) : null}
            {items.length === 0 ? <p className="text-xs text-foreground/50">No match</p> : null}
            {groupNodesByType(items).map((group) => (
                <div key={group.type} role="group" aria-label={group.label}>
                    <h3 className="mb-1 text-[10px] font-medium uppercase tracking-wide text-muted-foreground">
                        {group.label}
                    </h3>
                    <ul className="flex flex-col gap-1">
                        {group.items.map((item) => {
                                            const current = item.id === currentId;
                            return (
                                <li key={item.id}>
                                    <Link
                                        to={`/node/${item.id}`}
                                        aria-current={current ? "page" : undefined}
                                        className={clsx(
                                            "flex min-h-8 items-center gap-2 rounded-[10px] border bg-card px-2 py-1.5 text-sm hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-ring",
                                            current ? "border-primary bg-accent ring-1 ring-primary" : "border-border",
                                        )}
                                    >
                                        <NodeRow node={item} className="flex-1" />
                                    </Link>
                                </li>
                            );
                        })}
                    </ul>
                </div>
            ))}
        </div>
    );
}

export default Sidebar;
