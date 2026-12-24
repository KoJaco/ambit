import clsx from "clsx";
import { useEffect, useId, useRef, useState } from "react";
import { Select } from "./ui/select";
import { Tooltip } from "./tooltip";
import {
    clearAssignment,
    createNode,
    deleteNode,
    getAssignment,
    getBuildOrder,
    getLevel,
    getNode,
    getRelationshipLevel,
    setAssignment,
    updateNode,
    type Assignment,
    type BuildOrder,
    type NodeDetail,
} from "../api";
import { history } from "../history";
import { checkNodeDelete, deleteNodeUndoable, nodeDeleteMessage } from "../delete-actions";
import { assignmentLabel, assignmentState } from "../assignment";
import {
    nodeGlyphClass,
    resolveIconComponent,
    resolveNodeColor,
    statusLabel,
} from "../node-presentation";
import { previewScope } from "../scope-preview";
import { AppearanceFields, AppearanceSummary } from "./appearance-editor";
import { CollapsibleSection } from "./collapsible-section";
import { Overlay } from "./overlay";
import { StatusIcon } from "./status-icon";
import { NodeEvidence, evidenceSummary, useNodeLedger, useNodeReadiness } from "./node-evidence";
import { PanelHeaderActions, RightRailPanel } from "./right-rail-panel";
import { nodeSettingsSummary } from "../node-settings";
import { INSPECTOR_CLOSE_REQUEST_EVENT, inspectorCloseAction, isInspectorDirty, restoreInspectorFocus, setInspectorDirty } from "../right-rail-state";
import {
    collectNodes,
    contractSummary,
    dependsText,
    normalizeContract,
    normalizeDependsOn,
    validateContract,
    type DependsOption,
} from "../node-contract";
import { BuildBadges, ContractFields, DependsPicker, ReviewFields } from "./node-contract-fields";
import { comparable, derivedReleasesOn, resolveSaveErrorTarget, reviewSummary, toPatch, validateVerify } from "../node-review";

const STATUSES = ["draft", "specified", "assigned", "in_progress", "needs_review", "done", "blocked"] as const;

export default function NodeInspector({
    nodeId,
    onClose,
    onSaved,
    onFocus,
    onDeleted,
    deleteRequest = 0,
    refreshKey = 0,
}: {
    refreshKey?: number;
    onDeleted?: () => void;
    // Bumped by the Delete key: opens the same confirmation as the button.
    deleteRequest?: number;
    nodeId: string;
    onClose: () => void;
    onSaved: () => void;
    onFocus?: () => void;
}) {
    const uid = useId();
    const settingsId = `${uid}-settings`;
    const appearanceId = `${uid}-appearance`;
    const contractId = `${uid}-contract`;
    const dependsId = `${uid}-depends`;
    const reviewId = `${uid}-review`;
    const [node, setNode] = useState<NodeDetail | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [saving, setSaving] = useState(false);
    const [appearanceOpen, setAppearanceOpen] = useState(false);
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [contractOpen, setContractOpen] = useState(false);
    const [dependsOpen, setDependsOpen] = useState(false);
    const [reviewOpen, setReviewOpen] = useState(false);
    const [evidenceOpen, setEvidenceOpen] = useState(false);
    // Refetched after a save or an outside change (refreshKey), so a recorded finding appears.
    const [readinessKey, setReadinessKey] = useState(0);
    const ledger = useNodeLedger(nodeId, refreshKey + readinessKey);
    const readiness = useNodeReadiness(nodeId, refreshKey + readinessKey);
    const [buildOrder, setBuildOrder] = useState<BuildOrder | null>(null);
    const [allNodes, setAllNodes] = useState<DependsOption[] | null>(null);
    const [presentationTouched, setPresentationTouched] = useState(false);
    const cancelDeleteRef = useRef<HTMLButtonElement>(null);
    const [deletePlan, setDeletePlan] = useState<{ count: number } | null>(null);
    const [deleteBusy, setDeleteBusy] = useState(false);
    const seenDeleteRequest = useRef(deleteRequest);
    // The node as last loaded or saved: what undo restores.
    const baseline = useRef<NodeDetail | null>(null);

    useEffect(() => {
        const ac = new AbortController();
        setNode(null);
        setError(null);
        setAppearanceOpen(false);
        setPresentationTouched(false);
        setContractOpen(false);
        setDependsOpen(false);
        setReviewOpen(false);
        getNode(nodeId, ac.signal)
            .then((loaded) => {
                baseline.current = loaded;
                setNode(loaded);
            })
            .catch((err: unknown) => {
                if (err instanceof DOMException && err.name === "AbortError") return;
                setError(err instanceof Error ? err.message : "node request failed");
            });
        return () => ac.abort();
    }, [nodeId]);

    // Tell the page whether unsaved edits are open, so a new proposal does not cover them.
    useEffect(() => {
        const dirty =
            !!node && (presentationTouched || JSON.stringify(comparable(node)) !== JSON.stringify(comparable(baseline.current)));
        setInspectorDirty(dirty);
    }, [node, presentationTouched]);
    useEffect(() => () => setInspectorDirty(false), []);

    // Closing with unsaved edits asks first (inline in the header). Escape keeps editing.
    const [confirmClose, setConfirmClose] = useState(false);
    const keepRef = useRef<HTMLButtonElement>(null);
    const headerRef = useRef<HTMLDivElement>(null);
    const requestClose = (request: "close" | "escape") => {
        const action = inspectorCloseAction({ dirty: isInspectorDirty(), confirming: confirmClose, request });
        if (action === "close") onClose();
        else if (action === "confirm") setConfirmClose(true);
        else keepEditing();
    };
    const keepEditing = () => setConfirmClose(false);
    // Runs after the prompt has left the DOM, so focus is read once it has really been dropped.
    const wasConfirming = useRef(false);
    useEffect(() => {
        const before = wasConfirming.current;
        wasConfirming.current = confirmClose;
        const lost = !document.activeElement || document.activeElement === document.body;
        if (restoreInspectorFocus(before, confirmClose, lost)) {
            headerRef.current?.querySelector<HTMLButtonElement>('button[aria-label="Close inspector"]')?.focus();
        }
    }, [confirmClose]);
    const requestCloseRef = useRef(requestClose);
    requestCloseRef.current = requestClose;
    useEffect(() => {
        const handler = () => requestCloseRef.current("close");
        window.addEventListener(INSPECTOR_CLOSE_REQUEST_EVENT, handler);
        return () => window.removeEventListener(INSPECTOR_CLOSE_REQUEST_EVENT, handler);
    }, []);
    useEffect(() => {
        if (confirmClose) keepRef.current?.focus();
    }, [confirmClose]);

    // Advisory build order, and the full node list (containers too) for the dependency picker. Refetched on every
    // model-changed event (refreshKey); the previous order stays until the new one arrives.
    useEffect(() => {
        const ac = new AbortController();
        getBuildOrder(undefined, ac.signal)
            .then(setBuildOrder)
            .catch(() => undefined);
        collectNodes((parent) => getLevel(parent, ac.signal).then((l) => l.children))
            .then((list) => {
                if (!ac.signal.aborted) setAllNodes(list);
            })
            .catch(() => undefined);
        return () => ac.abort();
    }, [refreshKey]);
    const nameOf = (id: string) => allNodes?.find((n) => n.id === id)?.name;

    const [assignment, setAssignmentState] = useState<Assignment | null>(null);
    const [otherName, setOtherName] = useState<string | null>(null);
    const [assignError, setAssignError] = useState<string | null>(null);
    const [assignBusy, setAssignBusy] = useState(false);

    // Refetched on mount, after set/clear, and on every model-changed event (refreshKey),
    // which the server also sends when local.json changes.
    useEffect(() => {
        const ac = new AbortController();
        getAssignment(ac.signal)
            .then((value) => {
                setAssignmentState(value);
                setAssignError(null);
            })
            .catch((err: unknown) => {
                if (err instanceof DOMException && err.name === "AbortError") return;
                setAssignError(err instanceof Error ? err.message : "assignment request failed");
            });
        return () => ac.abort();
    }, [nodeId, refreshKey]);

    const otherId = assignmentState(assignment, nodeId) === "other" ? assignment?.node_id ?? null : null;
    useEffect(() => {
        setOtherName(null);
        if (!otherId) return;
        const ac = new AbortController();
        getNode(otherId, ac.signal)
            .then((other) => setOtherName(other.name))
            .catch(() => undefined);
        return () => ac.abort();
    }, [otherId, refreshKey]);

    async function changeAssignment(action: () => Promise<void>) {
        setAssignBusy(true);
        setAssignError(null);
        try {
            await action();
            setAssignmentState(await getAssignment());
        } catch (err) {
            setAssignError(err instanceof Error ? err.message : "assignment change failed");
        } finally {
            setAssignBusy(false);
        }
    }

    // Children and relationship count come from the server each time they are needed.
    async function checkDelete(target: NodeDetail) {
        const own = await getLevel(target.id);
        const parentLevel = target.relationship_id
            ? await getRelationshipLevel(target.relationship_id)
            : await getLevel(target.parent_id || undefined);
        return checkNodeDelete(target.id, own.children?.length ?? 0, parentLevel);
    }

    async function startDelete() {
        if (!node || deleteBusy) return;
        setDeleteBusy(true);
        setError(null);
        try {
            const check = await checkDelete(node);
            if (check.ok) setDeletePlan({ count: check.relationshipCount });
            else setError(check.reason);
        } catch (err) {
            setError(err instanceof Error ? err.message : "delete check failed");
        } finally {
            setDeleteBusy(false);
        }
    }

    async function confirmDelete() {
        if (!node || !deletePlan) return;
        setDeleteBusy(true);
        setError(null);
        try {
            // The model may have changed since the prompt; re-check so undo is only offered when
            // the delete took nothing but the node (a changed count clears history instead).
            const fresh = await checkDelete(node);
            if (!fresh.ok) {
                setDeletePlan(null);
                setError(fresh.reason);
                return;
            }
            const count = fresh.relationshipCount === deletePlan.count ? deletePlan.count : Math.max(1, fresh.relationshipCount);
            await deleteNodeUndoable(node, count, { history, deleteNode, createNode });
            onClose();
            onDeleted?.();
        } catch (err) {
            setError(err instanceof Error ? err.message : "delete failed");
        } finally {
            setDeleteBusy(false);
        }
    }

    // A request that arrives while the node is still loading is held and run once it has loaded.
    const deleteWaiting = useRef(false);
    useEffect(() => {
        if (deleteRequest === seenDeleteRequest.current) return;
        seenDeleteRequest.current = deleteRequest;
        if (node) void startDelete();
        else deleteWaiting.current = true;
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [deleteRequest]);
    useEffect(() => {
        if (!node || !deleteWaiting.current) return;
        deleteWaiting.current = false;
        void startDelete();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [node]);

    const contractInvalid = !!node && (validateContract(node.contract).length > 0 || validateVerify(node.verify).length > 0);

    async function save() {
        if (!node) return;
        setSaving(true);
        setError(null);
        try {
            const before = baseline.current;
            const patch = toPatch(node, presentationTouched, before);
            const saved = await updateNode(node.id, patch);
            if (before) {
                // Undo restores contract and dependencies only when this save changed them.
                const undoPatch = toPatch(before, true, node, patch);
                history.record({
                    label: `edit ${before.name}`,
                    undo: async () => void (await updateNode(node.id, undoPatch)),
                    redo: async () => void (await updateNode(node.id, patch)),
                });
            }
            baseline.current = saved;
            setNode(saved);
            setPresentationTouched(false);
            onSaved();
        } catch (err) {
            setError(err instanceof Error ? err.message : "save failed");
        } finally {
            setSaving(false);
        }
    }

    const preview = node
        ? previewScope({
            implementation: node.implementation,
            scope: node.scope,
            protected: node.protected,
        })
        : null;

    const errorTarget = error ? resolveSaveErrorTarget(error) : null;
    const markPresentation = () => setPresentationTouched(true);

    const state = assignmentState(assignment, nodeId);
    const summary = node ? nodeSettingsSummary(node, state) : [];
    // The header holds the actions outside the scrolling body, so the body's scrollbar never runs
    // behind the theme toggle or the close button.
    const header = (
        <div ref={headerRef} className="-mb-4 flex shrink-0 items-center justify-between gap-3">
            {!node || !preview ? (
                <h2 className="font-semibold">Inspector</h2>
            ) : (
                <span
                    className={nodeGlyphClass(resolveNodeColor(node.type, node.color), "lg")}
                    aria-hidden
                >
                    {(() => {
                        const Icon = resolveIconComponent(node.icon);
                        return <Icon className="size-5" strokeWidth={2} />;
                    })()}
                </span>
            )}
            <PanelHeaderActions onClose={() => requestClose("close")} closeLabel="Close inspector" />
        </div>
    );

    return (
        <RightRailPanel label="Inspector" className="!overflow-hidden" onPointerDown={() => onFocus?.()}>
            {header}
            {confirmClose ? (
                <div
                    role="group"
                    aria-label="Discard changes?"
                    className="flex shrink-0 flex-wrap items-center gap-2 rounded-[14px] border border-border bg-accent px-3 py-2"
                    onKeyDown={(event) => {
                        if (event.key !== "Escape") return;
                        event.preventDefault();
                        event.stopPropagation();
                        requestClose("escape");
                    }}
                >
                    <p className="mr-auto text-sm font-medium">Discard changes?</p>
                    <button
                        ref={keepRef}
                        type="button"
                        className="rounded-full border border-border bg-card px-3 py-1 text-sm hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                        onClick={keepEditing}
                    >
                        Keep editing
                    </button>
                    <button
                        type="button"
                        className="rounded-full border border-destructive px-3 py-1 text-sm text-destructive hover:bg-card focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                        onClick={() => {
                            setConfirmClose(false);
                            onClose();
                        }}
                    >
                        Discard
                    </button>
                </div>
            ) : null}
            {error && errorTarget === "general" ? (
                <p role="alert" className="shrink-0 text-destructive">
                    {error}
                </p>
            ) : null}
            {node && preview ? (
                <>
                    <div className="relative flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto p-1 [scrollbar-gutter:stable]">
                        <div className="flex flex-col gap-2">
                            <input
                                aria-label="Name"
                                className={clsx(inputClass, "text-lg font-semibold")}
                                value={node.name}
                                onChange={(event) => setNode({ ...node, name: event.target.value })}
                            />
                            <p className="text-xs text-muted-foreground">
                                Node id <code className="font-mono">{node.id}</code>
                            </p>
                            <input
                                aria-label="Type"
                                className={clsx(inputClass, "text-xs text-muted-foreground")}
                                value={node.type}
                                onChange={(event) => setNode({ ...node, type: event.target.value })}
                            />
                            <BuildBadges order={buildOrder} id={node.id} nameOf={nameOf} />
                        </div>
                        <div className="flex flex-col gap-2">
                            <label htmlFor={`${uid}-spec`} className={sectionLabelClass}>
                                Spec
                            </label>
                            <textarea
                                id={`${uid}-spec`}
                                rows={12}
                                className={clsx(inputClass, "min-h-56 resize-y text-sm leading-relaxed")}
                                placeholder="What this node is responsible for."
                                value={node.markdown}
                                onChange={(event) => setNode({ ...node, markdown: event.target.value })}
                            />
                        </div>
                        <div className="flex flex-col gap-2">
                            <label htmlFor={`${uid}-status`} className={sectionLabelClass}>
                                Status
                            </label>
                            <div className="flex items-center gap-2">
                                <Select
                                    id={`${uid}-status`}
                                    className="flex-1"
                                    value={node.status}
                                    onChange={(status) => setNode({ ...node, status })}
                                    options={statusOptions(node.status).map((status) => ({ value: status, label: statusLabel(status), icon: <StatusIcon status={status} /> }))}
                                />
                            </div>
                        </div>
                        <CollapsibleSection
                            title="Evidence"
                            id={`${reviewId}-evidence`}
                            open={evidenceOpen}
                            onToggle={() => setEvidenceOpen((open) => !open)}
                            maxHeightClass="max-h-[60vh]"
                            summary={<span className="text-xs text-muted-foreground">{evidenceSummary(ledger.data?.summary)}</span>}
                        >
                            <NodeEvidence
                                summary={ledger.data?.summary}
                                records={ledger.data?.records ?? []}
                                error={ledger.error}
                                readiness={readiness.data}
                                readinessError={readiness.error}
                                onChanged={() => setReadinessKey((k) => k + 1)}
                                deliverables={node.deliverables ?? []}
                            />
                        </CollapsibleSection>
                        <section aria-labelledby={`${uid}-settings`} className="flex shrink-0 flex-col gap-2">
                            <h3 id={`${uid}-settings`} className={sectionLabelClass}>
                                Settings
                            </h3>
                            <div className="divide-y divide-border overflow-hidden rounded-[14px] border border-border bg-accent/25">
                        <CollapsibleSection
                            flat
                            title="Contract"
                            id={contractId}
                            open={contractOpen || errorTarget === "contract"}
                            onToggle={() => setContractOpen((open) => !open)}
                            maxHeightClass="max-h-[60vh]"
                            summary={<span className="text-xs text-muted-foreground">{contractSummary(node.contract)}</span>}
                        >
                            <ContractFields
                                value={node.contract}
                                onChange={(next) => setNode({ ...node, contract: next })}
                                serverError={errorTarget === "contract" ? error : null}
                            />
                        </CollapsibleSection>
                        <CollapsibleSection
                            flat
                            title="Depends on"
                            id={dependsId}
                            open={dependsOpen || errorTarget === "depends"}
                            onToggle={() => setDependsOpen((open) => !open)}
                            summary={
                                <span className="text-xs text-muted-foreground">
                                    {dependsText(node.depends_on, (id) => nameOf(id) ?? buildOrder?.order.find((o) => o.id === id)?.name ?? id)}
                                </span>
                            }
                        >
                            <DependsPicker
                                selfId={node.id}
                                value={node.depends_on}
                                nodes={allNodes}
                                onChange={(next) => setNode({ ...node, depends_on: next })}
                                serverError={errorTarget === "depends" ? error : null}
                            />
                        </CollapsibleSection>
                        <CollapsibleSection
                            flat
                            title="Review"
                            id={reviewId}
                            open={reviewOpen || errorTarget === "review"}
                            onToggle={() => setReviewOpen((open) => !open)}
                            maxHeightClass="max-h-[60vh]"
                            summary={<span className="text-xs text-muted-foreground">{reviewSummary(node)}</span>}
                        >
                            <ReviewFields
                                risk={node.risk}
                                review={node.review}
                                verify={node.verify}
                                releasesOn={node.releases_on}
                                releasesDefault={derivedReleasesOn(node)}
                                onReleasesOn={(next) => setNode({ ...node, releases_on: next === "" ? undefined : next })}
                                onChange={(next) => setNode({ ...node, ...next })}
                                serverError={errorTarget === "review" ? error : null}
                            />
                        </CollapsibleSection>
                        <CollapsibleSection
                            flat
                            title="Appearance"
                            id={appearanceId}
                            open={appearanceOpen}
                            onToggle={() => setAppearanceOpen((open) => !open)}
                            summary={<AppearanceSummary type={node.type} value={{ icon: node.icon, color: node.color, renderer: node.renderer }} />}
                        >
                            <AppearanceFields
                                type={node.type}
                                value={{ icon: node.icon, color: node.color, renderer: node.renderer }}
                                onChange={(next) => {
                                    markPresentation();
                                    setNode({ ...node, ...next });
                                }}
                                schema={node.schema}
                                onChangeSchema={(rows) => {
                                    markPresentation();
                                    setNode({ ...node, schema: rows });
                                }}
                            />
                        </CollapsibleSection>
                        <CollapsibleSection
                            flat
                            title="Advanced"
                            id={settingsId}
                            open={settingsOpen}
                            onToggle={() => setSettingsOpen((open) => !open)}
                            summary={
                                <span className="flex flex-wrap gap-1.5">
                                    {summary.map((item) => (
                                        <span
                                            key={item.kind}
                                            className={clsx(
                                                "rounded-full px-2 py-0.5 text-[11px]",
                                                item.kind === "scope"
                                                    ? "bg-muted text-muted-foreground"
                                                    : "bg-primary/10 font-medium text-primary",
                                            )}
                                        >
                                            {item.label}
                                        </span>
                                    ))}
                                </span>
                            }
                        >
                            <div className="flex flex-col gap-5">
                                            <div className="flex flex-col gap-2">
                                                <label htmlFor={`${uid}-impl`} className={sectionLabelClass}>
                                                    Implemented in
                                                </label>
                                                <p id={`${uid}-impl-hint`} className="text-xs text-muted-foreground">
                                                    One glob per line
                                                </p>
                                                <textarea
                                                    id={`${uid}-impl`}
                                                    aria-describedby={`${uid}-impl-hint`}
                                                    className={clsx(inputClass, "min-h-16 font-mono text-xs")}
                                                    value={node.implementation.join("\n")}
                                                    onChange={(event) =>
                                                        setNode({ ...node, implementation: event.target.value.split("\n") })
                                                    }
                                                />
                                            </div>
                                            <div className="flex flex-col gap-2">
                                                <label htmlFor={`${uid}-scope`} className={sectionLabelClass}>
                                                    Agent may edit
                                                </label>
                                                <textarea
                                                    id={`${uid}-scope`}
                                                    className={clsx(inputClass, "min-h-16 font-mono text-xs")}
                                                    placeholder="Empty: same as Implemented in"
                                                    value={node.scope.join("\n")}
                                                    onChange={(event) =>
                                                        setNode({ ...node, scope: event.target.value.split("\n") })
                                                    }
                                                />
                                                <p className="text-xs text-muted-foreground">
                                                    {preview.defaultsToImplementation
                                                        ? "Empty scope defaults to implementation."
                                                        : "Scope covers the globs written above."}
                                                </p>
                                                <ul className="flex flex-wrap gap-1.5" aria-label="Effective globs">
                                                    {preview.globs.length > 0 ? (
                                                        preview.globs.map((glob) => (
                                                            <li
                                                                key={glob}
                                                                className="rounded-full bg-muted px-2 py-0.5 font-mono text-[11px] text-muted-foreground"
                                                            >
                                                                {glob}
                                                            </li>
                                                        ))
                                                    ) : (
                                                        <li className="font-mono text-xs text-muted-foreground">(no globs)</li>
                                                    )}
                                                </ul>
                                            </div>
                                            <div className="flex items-start gap-3">
                                                <button
                                                    type="button"
                                                    role="switch"
                                                    aria-checked={node.protected}
                                                    aria-labelledby={`${uid}-protected`}
                                                    aria-describedby={`${uid}-protected-help`}
                                                    className={clsx(
                                                        "relative mt-0.5 inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
                                                        node.protected ? "bg-primary" : "bg-border",
                                                    )}
                                                    onClick={() => setNode({ ...node, protected: !node.protected })}
                                                >
                                                    <span
                                                        aria-hidden
                                                        className={clsx(
                                                            "inline-block size-4 rounded-full bg-card transition-transform",
                                                            node.protected ? "translate-x-[18px]" : "translate-x-0.5",
                                                        )}
                                                    />
                                                </button>
                                                <div className="flex flex-col gap-0.5">
                                                    <span id={`${uid}-protected`} className="text-sm font-medium">
                                                        Protected
                                                    </span>
                                                    <span id={`${uid}-protected-help`} className="text-xs text-muted-foreground">
                                                        Agents cannot edit this node's files, regardless of assignment.
                                                    </span>
                                                </div>
                                            </div>
                                            <div className="flex flex-col gap-1.5 border-t border-border pt-4">
                                                <span className={sectionLabelClass}>Agent assignment</span>
                                                <p className="text-sm" role="status">
                                                    {assignmentLabel(
                                                        assignment,
                                                        node.id,
                                                        otherId && otherName ? [{ id: otherId, name: otherName }] : [],
                                                    )}
                                                </p>
                                                <p className="text-xs text-muted-foreground">
                                                    Agents are limited to this node's 'Agent may edit' scope (ambit check, MCP check_scope)
                                                </p>
                                                {assignError ? <p className="text-xs text-destructive">{assignError}</p> : null}
                                                <div className="flex flex-wrap gap-2">
                                                    <button
                                                        type="button"
                                                        className="rounded-full bg-accent px-3 py-1 text-xs font-medium hover:bg-accent/70 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-60"
                                                        disabled={assignBusy || state === "this"}
                                                        onClick={() => {
                                                            void changeAssignment(() => setAssignment(node.id));
                                                        }}
                                                    >
                                                        Assign agent to this node
                                                    </button>
                                                    <button
                                                        type="button"
                                                        className="rounded-full bg-accent px-3 py-1 text-xs font-medium hover:bg-accent/70 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-60"
                                                        disabled={assignBusy || state === "none"}
                                                        onClick={() => {
                                                            void changeAssignment(clearAssignment);
                                                        }}
                                                    >
                                                        Clear assignment
                                                    </button>
                                                </div>
                                            </div>
                                        </div>
                        </CollapsibleSection>
                            </div>
                        </section>
                        <section aria-labelledby={`${uid}-danger`} className="shrink-0 rounded-[14px] border border-destructive/40 bg-destructive/5 p-3">
                            <h3 id={`${uid}-danger`} className="text-xs font-medium uppercase tracking-wide text-destructive">
                                Danger zone
                            </h3>
                            <p className="mt-1 text-xs text-muted-foreground">Deleting removes this node from the model.</p>
                            <button
                                type="button"
                                disabled={deleteBusy}
                                className="mt-2 rounded-full border border-destructive/40 bg-card px-3 py-1.5 text-sm text-destructive hover:bg-destructive/10 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:opacity-50"
                                onClick={() => void startDelete()}
                            >
                                Delete node…
                            </button>
                        </section>
                        {deletePlan ? (
                            <Overlay variant="dialog" labelledBy={`${uid}-confirm`} onClose={() => setDeletePlan(null)} initialFocusRef={cancelDeleteRef}>
                                <div className="p-5 text-sm">
                                    <h2 id={`${uid}-confirm`} className="text-base font-semibold">
                                        Delete {node.name}?
                                    </h2>
                                    <p className="mt-2">{nodeDeleteMessage(node.name, deletePlan.count)}</p>
                                    <div className="mt-4 flex justify-end gap-2">
                                        <button
                                            ref={cancelDeleteRef}
                                            type="button"
                                            className="rounded-full border border-border px-3 py-1.5 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary"
                                            onClick={() => setDeletePlan(null)}
                                        >
                                            Cancel
                                        </button>
                                        <button
                                            type="button"
                                            disabled={deleteBusy}
                                            className="rounded-full bg-destructive px-3 py-1.5 text-destructive-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary disabled:opacity-50"
                                            onClick={() => void confirmDelete()}
                                        >
                                            Delete node
                                        </button>
                                    </div>
                                </div>
                            </Overlay>
                        ) : null}
                    </div>
                    <div className="flex shrink-0 items-center justify-between gap-3 border-t border-border pt-3">
                        <span className="min-w-0 truncate font-mono text-[11px] text-muted-foreground">
                            .arch/nodes/{node.id}.json
                        </span>
                        <button
                            type="button"
                            className="shrink-0 rounded-full bg-primary px-4 py-1.5 text-sm font-medium text-primary-foreground hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-60"
                            disabled={saving || contractInvalid}
                            onClick={() => {
                                void save();
                            }}
                        >
                            {saving ? "Saving" : "Save"}
                        </button>
                    </div>
                </>
            ) : null}
        </RightRailPanel>
    );
}

const inputClass =
    "w-full rounded-[10px] border border-transparent bg-background px-2.5 py-1.5 hover:border-border focus:border-primary focus:outline-none focus-visible:ring-2 focus-visible:ring-ring/40";
const sectionLabelClass = "text-xs font-medium uppercase tracking-wide text-muted-foreground";

function statusOptions(current: string): readonly string[] {
    if ((STATUSES as readonly string[]).includes(current)) return STATUSES;
    return [current, ...STATUSES];
}

