import type { Route } from "./+types/home";
import { Sidebar } from "../components/Sidebar";
import FlowCanvas from "../components/FlowCanvas";
import NodeInspector from "../components/node-inspector";
import { ControlBar } from "../components/ControlBar";
import type { ControlBarTool } from "../components/types";
import clsx from "clsx";
import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { ModeToggle } from "~/components/ui/mode-toggle";
import { ReactFlowProvider } from "@xyflow/react";
import { UIProvider } from "../components/ui-context";
import { useParams, useLocation, useNavigate } from "react-router";
import { getNode, subscribeEvents } from "../api";
import { Breadcrumbs } from "../components/Breadcrumbs";
import { PartBanner } from "../components/part-banner";
import { partSelection } from "../part-selection";
import { isSoleRootOfPart } from "../parts-scope";
import ScreenSizeAlert from "../components/ScreenSizeAlert";
import { ProposalReview } from "../components/proposal-review";
import { RightRailStack, type RightRailFront } from "../components/right-rail-stack";
import { EdgeActions } from "../components/edge-actions";
import type { ProposalDiff, Relationship } from "../api";
import type { CanvasPreview } from "../ghost-preview";
import { containingLevelHref, readGoToSelect } from "../method-ui";
import { previewTarget } from "../proposal-preview";
import { returnNodeIdAfterDelete } from "../relationship-breadcrumb";
import {
    floatingToggleMode,
    frontAfterReviewChange,
    isEditableElement,
    isInspectorDirty,
    shouldAutoOpenReview,
    useRailState,
} from "../right-rail-state";
import { history, isOutsideChange, StaleEntryError, stepNote, useHistory } from "../history";
import { useDesktopViewport } from "../hooks/use-desktop-viewport";

export function meta({}: Route.MetaArgs) {
    return [
        { title: "ambit" },
        { name: "description", content: "Architecture canvas" },
    ];
}

export default function Home() {
    const desktopViewport = useDesktopViewport();
    const { nodeId, relationshipId } = useParams();
    const location = useLocation();
    const navigate = useNavigate();
    // A part's only root has one view, the part itself; its own page would be a second picture of it.
    const selectedPart = useSyncExternalStore(partSelection.subscribe, () => partSelection.get().part, () => null);
    useEffect(() => {
        if (!relationshipId && isSoleRootOfPart(nodeId, selectedPart)) navigate("/", { replace: true, state: location.state });
    }, [nodeId, relationshipId, selectedPart, navigate, location.state]);
    const [tool, setTool] = useState<ControlBarTool>("grab");
    const [refreshKey, setRefreshKey] = useState(0);
    const [proposalRefreshKey, setProposalRefreshKey] = useState(0);
    const [selectedEdge, setSelectedEdge] = useState<Relationship | null>(null);
    const toggleMode = floatingToggleMode(useRailState());
    useEffect(
        () =>
            subscribeEvents({
                onModelChanged: () => {
                    // A change we did not make invalidates every recorded undo step.
                    if (isOutsideChange()) history.clear();
                    setRefreshKey((value) => value + 1);
                },
                onIntegrityChanged: () => setRefreshKey((value) => value + 1),
                onProposalsChanged: () => setProposalRefreshKey((value) => value + 1),
            }),
        [],
    );
    const [selectedId, setSelectedId] = useState<string | null>(null);
    // Bumped by Delete/Backspace; the open inspector panel turns it into its confirmation.
    const [deleteRequest, setDeleteRequest] = useState(0);
    const historyView = useHistory();
    const [historyEpoch, setHistoryEpoch] = useState(0);
    const [historyNote, setHistoryNote] = useState<string | null>(null);
    useEffect(() => {
        if (!historyNote) return;
        const timer = window.setTimeout(() => setHistoryNote(null), historyNote.includes("proposal") ? 6000 : 3000);
        return () => window.clearTimeout(timer);
    }, [historyNote]);
    async function stepHistory(dir: "undo" | "redo") {
        try {
            const entry = history.peek(dir);
            const label = await history[dir]();
            if (!label) return;
            const extra = dir === "undo" ? entry?.undoNote?.() : undefined;
            setHistoryNote(stepNote(dir, label, extra));
        } catch (err) {
            if (err instanceof StaleEntryError) {
                // Only the refused entry is dropped; the rest of the history stays usable.
                setHistoryNote(err.message);
                setHistoryEpoch((value) => value + 1);
                setRefreshKey((value) => value + 1);
                return;
            }
            history.clear();
            setHistoryNote(`Could not ${dir}: ${err instanceof Error ? err.message : "request failed"}. History cleared.`);
        }
        // Reload what the steps touched; the inspector remounts so it shows the restored values.
        setHistoryEpoch((value) => value + 1);
        setRefreshKey((value) => value + 1);
    }
    const [frontPanel, setFrontPanel] = useState<RightRailFront>("review");
    // When Review unmounts (closed, or no proposals left) the inspector must not stay "behind" a stale choice.
    const reviewMounted = useRailState().review > 0;
    useEffect(() => {
        setFrontPanel((front) => frontAfterReviewChange(front, reviewMounted));
    }, [reviewMounted]);
    // Whether the Review panel is shown. Closing it keeps the proposals; the toolbar badge reopens it.
    const [reviewOpen, setReviewOpen] = useState(true);
    // Preview on a proposal: close Review so the canvas is clear, then go to the level that holds the change.
    async function showPreview(diff: ProposalDiff) {
        setReviewOpen(false);
        setFrontPanel("inspector");
        const target = previewTarget(diff);
        if (!target) return;
        try {
            const parentId = target.kind === "level" ? target.parentId : ((await getNode(target.id)).parent_id ?? null);
            navigate(containingLevelHref(parentId));
        } catch {
            // The node may not exist yet; stay on this level.
        }
    }
    function showReview() {
        setReviewOpen(true);
        setFrontPanel("review");
    }
    // Ghost preview on the canvas: proposals the Review panel has switched on, the element a row
    // or ghost is pointing at, and a request from a ghost to open an item in the panel.
    const [previewDiffs, setPreviewDiffs] = useState<ProposalDiff[]>([]);
    const [highlightKey, setHighlightKey] = useState<string | null>(null);
    const [openItem, setOpenItem] = useState<{ proposalId: string; index: number; nonce: number } | null>(null);
    const canvasPreview = useMemo<CanvasPreview>(
        () => ({
            diffs: previewDiffs,
            highlightKey,
            onHover: setHighlightKey,
            onActivate: (proposalId, index) => {
                setOpenItem((current) => ({ proposalId, index, nonce: (current?.nonce ?? 0) + 1 }));
                showReview();
            },
        }),
        [previewDiffs, highlightKey], // eslint-disable-line react-hooks/exhaustive-deps
    );
    const [pendingReviewIds, setPendingReviewIds] = useState<string[]>([]);
    // Proposals already offered to the user. null until the first load, so proposals that were
    // waiting when the page opened do not count as new.
    const seenProposals = useRef<Set<string> | null>(null);
    function onPendingReview(ids: string[]) {
        setPendingReviewIds(ids);
        if (seenProposals.current === null) {
            seenProposals.current = new Set(ids);
            return;
        }
        const open = shouldAutoOpenReview({
            pendingIds: ids,
            seenIds: seenProposals.current,
            editingFocus: isEditableElement(document.activeElement),
            inspectorDirty: isInspectorDirty(),
        });
        ids.forEach((id) => seenProposals.current?.add(id));
        if (open) showReview();
    }
    const recenterRef = useRef<null | (() => void)>(null);
    // Experiment: draw links to hub nodes as stubs. Kept in the browser only, so it is easy to drop.
    const [hubStubs, setHubStubs] = useState(false);
    useEffect(() => {
        try {
            setHubStubs(window.localStorage.getItem("ambit:hub-stubs") === "1");
        } catch {
            // Stays off.
        }
    }, []);
    const toggleHubStubs = () =>
        setHubStubs((on) => {
            try {
                window.localStorage.setItem("ambit:hub-stubs", on ? "0" : "1");
            } catch {
                // Not remembered.
            }
            return !on;
        });
    const tidyRef = useRef<null | (() => void | Promise<void>)>(null);
    const zoomRef = useRef<{ zoomIn: () => void; zoomOut: () => void } | null>(
        null
    );

    useEffect(() => {
        setSelectedId(null);
        setSelectedEdge(null);
    }, [nodeId, relationshipId]);

    // "Go to" from the Model check sheet: select the item on this level, focus its inspector and say so.
    // Declared after the reset above so it wins when the level changes in the same navigation.
    useEffect(() => {
        const select = readGoToSelect(location.state);
        if (!select) return;
        if (select.kind === "node") {
            setSelectedId(select.id);
            setSelectedEdge(null);
        } else {
            setSelectedEdge(select.rel);
            setSelectedId(null);
        }
        setFrontPanel("inspector");
        setHistoryNote(`Showing ${select.name}`);
        let tries = 0;
        let raf = 0;
        const focusInspector = () => {
            const panel = document.querySelector<HTMLElement>('aside[aria-label="Inspector"]');
            if (panel) panel.focus();
            else if (tries++ < 30) raf = window.requestAnimationFrame(focusInspector);
        };
        raf = window.requestAnimationFrame(focusInspector);
        return () => window.cancelAnimationFrame(raf);
    }, [location.key]); // eslint-disable-line react-hooks/exhaustive-deps

    if (!desktopViewport) {
        return <ScreenSizeAlert />;
    }

    return (
        <div className="fixed top-0 left-0 h-dvh w-full overflow-hidden bg-background">
            <UIProvider>
                {/* Header, sidebar and toolbar come first in DOM (and tab) order: the canvas has dozens of focusable edges. The overlay is absolutely positioned above the canvas (z-40), so this does not change the layout. */}
                <div className="pointer-events-none absolute top-0 left-0 z-40 flex h-full w-full flex-col gap-4 p-4">
                    <header className="flex h-8 shrink-0 items-center justify-between">
                        <div className="pointer-events-auto">
                            <Breadcrumbs
                                nodeId={nodeId}
                                relationshipId={relationshipId}
                                refreshKey={refreshKey}
                            />
                        </div>
                        {toggleMode === "hidden" ? null : (
                            <div className={clsx("pointer-events-auto", toggleMode === "shifted" && "mr-[min(440px,92vw)]")}>
                                <ModeToggle />
                            </div>
                        )}
                    </header>
                    <div className="pointer-events-none absolute top-14 left-1/2 z-40 -translate-x-1/2">
                        <PartBanner nodeId={nodeId} refreshKey={refreshKey} />
                    </div>
                    <div className="relative min-h-0 flex-1">
                        <Sidebar
                            nodeId={nodeId}
                            relationshipId={relationshipId}
                            refreshKey={refreshKey}
                            onMutated={() => setRefreshKey((value) => value + 1)}
                        />
                    </div>
                    <ControlBar
                        selectedTool={tool}
                        onSelectTool={setTool}
                        onRecenter={() => recenterRef.current?.()}
                        onTidy={() => void tidyRef.current?.()}
                        hubStubs={hubStubs}
                        onToggleHubStubs={toggleHubStubs}
                        onZoomIn={() => zoomRef.current?.zoomIn()}
                        onZoomOut={() => zoomRef.current?.zoomOut()}
                        onUndo={historyView.canUndo && !historyView.busy ? () => void stepHistory("undo") : undefined}
                        onDelete={
                            selectedEdge || selectedId
                                ? () => {
                                      setFrontPanel("inspector");
                                      setDeleteRequest((value) => value + 1);
                                  }
                                : undefined
                        }
                        onRedo={historyView.canRedo && !historyView.busy ? () => void stepHistory("redo") : undefined}
                        undoLabel={historyView.undoLabel}
                        redoLabel={historyView.redoLabel}
                        externalVersion={refreshKey + proposalRefreshKey}
                        reviewCount={pendingReviewIds.length}
                        onOpenReview={() => {
                            showReview();
                            window.requestAnimationFrame(() => document.getElementById("review-heading")?.focus());
                        }}
                    />
                </div>
                <ReactFlowProvider>
                    <FlowCanvas
                        nodeId={nodeId}
                        relationshipId={relationshipId}
                        refreshKey={refreshKey}
                        preview={canvasPreview}
                        tool={tool === "grab" ? "grab" : "pointer"}
                        inspectedId={selectedEdge ? null : selectedId}
                        onPaneClick={() => setReviewOpen(false)}
                        onSelectNode={(id) => {
                            setSelectedId(id);
                            if (id === null) return;
                            setSelectedEdge(null);
                            setFrontPanel("inspector");
                        }}
                        onSelectEdge={(edge) => {
                            setSelectedEdge(edge);
                            setSelectedId(null);
                            if (edge) setFrontPanel("inspector");
                        }}
                        onProposalStaged={() => {
                            setProposalRefreshKey((value) => value + 1);
                            showReview();
                        }}
                        onRequestRecenterRef={(fn) => {
                            recenterRef.current = fn;
                        }}
                        hubStubs={hubStubs}
                        onRequestTidyRef={(fn) => {
                            tidyRef.current = fn;
                        }}
                        onRequestZoomRef={(api) => {
                            zoomRef.current = api;
                        }}
                    />
                </ReactFlowProvider>
                <div
                    role="status"
                    aria-live="polite"
                    className="pointer-events-none absolute bottom-20 left-1/2 z-50 w-max max-w-[min(32rem,calc(100%-26rem))] -translate-x-1/2"
                >
                    {!reviewOpen && previewDiffs.length > 0 ? (
                        <div className="pointer-events-auto mb-2 flex items-center justify-center gap-2 rounded-full border border-border bg-card py-1 pr-1 pl-3 text-xs shadow-md">
                            <span>
                                Previewing {previewDiffs.length === 1 ? (previewDiffs[0].summary ?? previewDiffs[0].proposal_id) : `${previewDiffs.length} proposals`}
                            </span>
                            <button
                                type="button"
                                className="inline-flex min-h-7 items-center rounded-full bg-primary px-3 text-xs font-medium text-primary-foreground hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                                onClick={() => {
                                    showReview();
                                    window.requestAnimationFrame(() => document.getElementById("review-heading")?.focus());
                                }}
                            >
                                Back to review
                            </button>
                        </div>
                    ) : null}
                    {historyNote ? (
                        <p className="break-words rounded-lg border border-border bg-card px-3 py-1.5 text-xs text-foreground shadow-md">
                            {historyNote}
                        </p>
                    ) : null}
                </div>
                <RightRailStack
                    front={frontPanel}
                    onFocusInspector={() => setFrontPanel("inspector")}
                    onFocusReview={() => setFrontPanel("review")}
                    inspector={
                        selectedEdge ? (
                            <EdgeActions
                                edge={selectedEdge}
                                onClose={() => setSelectedEdge(null)}
                                onMutated={() => setRefreshKey((value) => value + 1)}
                                onDeleted={() => {
                                    const deleted = selectedEdge;
                                    setSelectedEdge(null);
                                    if (relationshipId && deleted?.id === relationshipId) {
                                        const fromNodeId = (location.state as { fromNodeId?: string } | null)
                                            ?.fromNodeId;
                                        const target = returnNodeIdAfterDelete(deleted, fromNodeId);
                                        if (target) navigate(`/node/${target}`);
                                        else navigate("/");
                                    }
                                }}
                                onFocus={() => setFrontPanel("inspector")}
                                deleteRequest={deleteRequest}
                            />
                        ) : selectedId ? (
                            <NodeInspector
                                key={`${selectedId}:${historyEpoch}`}
                                nodeId={selectedId}
                                refreshKey={refreshKey}
                                onClose={() => setSelectedId(null)}
                                onSaved={() => setRefreshKey((value) => value + 1)}
                                onDeleted={() => {
                                    setSelectedId(null);
                                    setRefreshKey((value) => value + 1);
                                }}
                                deleteRequest={deleteRequest}
                                onFocus={() => setFrontPanel("inspector")}
                            />
                        ) : null
                    }
                    review={
                        <ProposalReview
                            refreshKey={refreshKey + proposalRefreshKey}
                            onFocus={() => setFrontPanel("review")}
                            open={reviewOpen}
                            onClose={() => {
                                setReviewOpen(false);
                                setFrontPanel("inspector");
                                window.requestAnimationFrame(() =>
                                    document.querySelector<HTMLElement>('[aria-label^="Review, "]')?.focus(),
                                );
                            }}
                            onPendingChange={onPendingReview}
                            onPreviewChange={setPreviewDiffs}
                            onPreviewRequest={showPreview}
                            onHighlight={setHighlightKey}
                            highlightKey={highlightKey}
                            openItem={openItem}
                        />
                    }
                />
            </UIProvider>
        </div>
    );
}
