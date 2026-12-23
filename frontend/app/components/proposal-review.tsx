import {
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    type ReactNode,
    type Ref,
} from "react";
import clsx from "clsx";
import {
    Check,
    ChevronLeft,
    Eye,
    EyeOff,
    ListChecks,
    Trash2,
    TriangleAlert,
    X,
} from "lucide-react";
import {
    acceptAll,
    acceptOperation,
    deleteProposal,
    getProposal,
    listProposals,
    rejectAll,
    rejectOperation,
    type AcceptAllResult,
    type OpDiff,
    type ProposalDiff,
    type ProposalSummary,
} from "../api";
import {
    detailCanAccept,
    detailNames,
    detailNeedsConfirm,
    proposalDetailBlocks,
    proposalDetailHead,
    proposalDetailView,
    unresolvedNodeIds,
} from "../proposal-detail";
import { isEditableElement, reviewEscapeAction } from "../right-rail-state";
import { useNodeSnapshots } from "../use-node-snapshots";
import { ProposalVisual } from "./proposal-visuals";
import { history, truncateLabel } from "../history";
import { ghostKey } from "../ghost-preview";
import { acceptedEntry } from "../proposal-history";
import {
    acceptAllPlan,
    hierarchySections,
    proposalOrigin,
    proposalRows,
    summarizeProposal,
    unresolvedParentIds,
    unresolvedRowIds,
    type HierarchyItem,
    type ReviewRow,
    type RowVerb,
} from "../proposal-rows";
import { PanelHeaderActions, RightRailPanel } from "./right-rail-panel";
import {
    changeSetLabel,
    proposalAge,
    proposalTimestamp,
} from "../proposal-meta";
import { usePanelPresence } from "../hooks/use-panel-presence";
import { ReviewOpActions } from "./review-op-actions";
import { Chip, IconButton, SheetCard, SheetSection } from "./sheet-ui";

type DetailSelection = { proposalId: string; index: number };

export function ProposalReview({
    refreshKey,
    onFocus,
    open = true,
    onClose,
    onPendingChange,
    onPreviewChange,
    onPreviewRequest,
    onHighlight,
    highlightKey,
    openItem,
}: {
    refreshKey: number;
    onFocus?: () => void;
    // When false the panel is hidden but proposals keep loading so the pending count stays current.
    open?: boolean;
    onClose?: () => void;
    // Ids of proposals that still have pending operations; called after each load.
    onPendingChange?: (ids: string[]) => void;
    // Proposals whose "Preview on canvas" is on (empty while the panel is closed).
    onPreviewChange?: (diffs: ProposalDiff[]) => void;
    // The user chose Preview on a proposal: the host closes the panel and shows its change.
    onPreviewRequest?: (diff: ProposalDiff) => void;
    // The op a row (or the open detail) points at; null when nothing does.
    onHighlight?: (key: string | null) => void;
    // The op the canvas currently points at, so its row can show it too.
    highlightKey?: string | null;
    // A ghost on the canvas was activated: open this item's detail.
    openItem?: { proposalId: string; index: number; nonce: number } | null;
}) {
    const [summaries, setSummaries] = useState<ProposalSummary[]>([]);
    const [diffs, setDiffs] = useState<Record<string, ProposalDiff>>({});
    const [skipped, setSkipped] = useState<
        Record<string, AcceptAllResult["skipped"]>
    >({});
    const [detail, setDetail] = useState<DetailSelection | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    // Proposals whose per-change accept/reject controls are shown; collapsed by default.
    // Proposal whose accept-all is waiting on the stale-operations confirmation.
    const [allPrompt, setAllPrompt] = useState<string | null>(null);
    // Which proposal's changes list is open; unset means open when it has three changes or fewer.
    const [changesOpen, setChangesOpen] = useState<Record<string, boolean>>({});
    const [loaded, setLoaded] = useState(false);
    const [fullDetailsOpen, setFullDetailsOpen] = useState(false);
    // Row that opened the detail view, so Back can return focus to it.
    const openedFrom = useRef<string | null>(null);
    const detailHeading = useRef<HTMLHeadingElement>(null);
    const listRef = useRef<HTMLDivElement>(null);
    const detailKey = detail ? `${detail.proposalId}:${detail.index}` : null;
    const wasDetail = useRef(false);
    const pendingCallback = useRef(onPendingChange);
    pendingCallback.current = onPendingChange;
    // The proposal the user chose to preview on the canvas. Until one is chosen, a lone pending
    // proposal previews by itself.
    const [previewId, setPreviewId] = useState<string | null>(null);
    const pendingProposals = summaries.filter(
        (proposal) =>
            !proposal.unreadable &&
            diffs[proposal.proposal_id]?.operations.some(
                (op) => op.status === "pending",
            ),
    );
    const previewOn = (id: string) =>
        previewId !== null
            ? previewId === id
            : pendingProposals.length === 1 &&
              pendingProposals[0].proposal_id === id;
    const previewKey = pendingProposals
        .filter((proposal) => previewOn(proposal.proposal_id))
        .map((proposal) => proposal.proposal_id)
        .join("\0");
    const previewCallback = useRef(onPreviewChange);
    previewCallback.current = onPreviewChange;
    useEffect(() => {
        if (!loaded) return;
        // An explicit choice keeps previewing while the panel is closed, so the canvas can be seen.
        const ids =
            (!open && previewId === null) || !previewKey
                ? []
                : previewKey.split("\0");
        previewCallback.current?.(
            ids
                .map((id) => diffs[id])
                .filter((diff): diff is ProposalDiff => !!diff),
        );
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [loaded, open, previewKey, previewId, diffs]);
    const highlightCallback = useRef(onHighlight);
    highlightCallback.current = onHighlight;
    useEffect(() => {
        if (!open) highlightCallback.current?.(null);
    }, [open]);
    useEffect(() => {
        if (openItem)
            setDetail({
                proposalId: openItem.proposalId,
                index: openItem.index,
            });
    }, [openItem?.nonce]); // eslint-disable-line react-hooks/exhaustive-deps

    useEffect(() => {
        if (!loaded) return;
        const ids = summaries
            .filter((proposal) => !proposal.unreadable)
            .filter((proposal) =>
                diffs[proposal.proposal_id]?.operations.some(
                    (op) => op.status === "pending",
                ),
            )
            .map((proposal) => proposal.proposal_id);
        pendingCallback.current?.(ids);
    }, [loaded, summaries, diffs]);

    useEffect(() => {
        const ac = new AbortController();
        setError(null);
        listProposals()
            .then(async ({ proposals }) => {
                if (ac.signal.aborted) return;
                const next: Record<string, ProposalDiff> = {};
                await Promise.all(
                    proposals
                        .filter((proposal) => !proposal.unreadable)
                        .map(async (proposal) => {
                            next[proposal.proposal_id] = await getProposal(
                                proposal.proposal_id,
                            );
                        }),
                );
                if (ac.signal.aborted) return;
                setSummaries(proposals);
                setDiffs(next);
                setLoaded(true);
            })
            .catch((err: unknown) => {
                if (ac.signal.aborted) return;
                setError(
                    err instanceof Error
                        ? err.message
                        : "proposal request failed",
                );
            });
        return () => ac.abort();
    }, [refreshKey]);

    useEffect(() => {
        setDetail(null);
    }, [refreshKey]);

    // While an item is open its element stays highlighted on the canvas.
    useEffect(() => {
        if (detailKey) highlightCallback.current?.(detailKey);
        else highlightCallback.current?.(null);
    }, [detailKey]);

    async function run(action: () => Promise<void>) {
        setBusy(true);
        setError(null);
        try {
            await action();
        } catch (err: unknown) {
            setError(
                err instanceof Error ? err.message : "proposal request failed",
            );
        } finally {
            setBusy(false);
        }
    }

    // Accepting is what changes the model, so it is what undo has to reverse. An accept that
    // cannot be reversed exactly clears history rather than leave steps that no longer fit.
    function recordAcceptance(
        proposalId: string,
        summary: string | undefined,
        ops: OpDiff[],
        applied: number[],
    ) {
        const done = ops.filter((op) => applied.includes(op.index));
        if (done.length === 0) return;
        const entry = acceptedEntry(
            summary || "accepted proposal",
            done,
            proposalId,
            done.map((op) => op.index),
        );
        if (entry) history.record(entry);
        else history.clear();
    }

    async function acceptRows(
        proposal: ProposalSummary,
        diff: ProposalDiff | undefined,
        rows: ReviewRow[],
        label: string,
    ) {
        await run(async () => {
            const done: number[] = [];
            for (const row of rows) {
                if (row.status !== "pending" || !row.canAccept) continue;
                await acceptOperation(
                    proposal.proposal_id,
                    row.index,
                    row.needsConfirm,
                );
                done.push(row.index);
            }
            recordAcceptance(
                proposal.proposal_id,
                label,
                diff?.operations ?? [],
                done,
            );
            await reloadOne(proposal.proposal_id, setSummaries, setDiffs);
        });
    }

    async function runAcceptAll(
        proposal: ProposalSummary,
        diff: ProposalDiff | undefined,
    ) {
        await run(async () => {
            const ops =
                diff?.operations.filter((op) => op.status === "pending") ?? [];
            const result = await acceptAll(proposal.proposal_id);
            setSkipped((current) => ({
                ...current,
                [proposal.proposal_id]: result.skipped,
            }));
            recordAcceptance(
                proposal.proposal_id,
                proposal.summary,
                ops,
                result.applied,
            );
            await reloadOne(proposal.proposal_id, setSummaries, setDiffs);
        });
    }

    async function rejectRows(proposalId: string, rows: ReviewRow[]) {
        await run(async () => {
            for (const row of rows) {
                if (row.status === "pending")
                    await rejectOperation(proposalId, row.index);
            }
            await reloadOne(proposalId, setSummaries, setDiffs);
        });
    }

    function renderRow(
        proposalId: string,
        diff: ProposalDiff | undefined,
        { row, label }: HierarchyItem,
        showActions: boolean,
    ): ReactNode {
        const proposal = summaries.find(
            (item) => item.proposal_id === proposalId,
        );
        return (
            <li
                key={row.key}
                className={clsx(
                    "group relative -mx-2 border-b border-border/60 px-2 transition-colors last:border-b-0 hover:bg-accent/50 focus-within:bg-accent/50",
                    highlightKey === ghostKey(proposalId, row.index) &&
                        "bg-accent/50",
                )}
                onMouseEnter={() =>
                    onHighlight?.(ghostKey(proposalId, row.index))
                }
                onMouseLeave={() => onHighlight?.(null)}
                onFocus={() => onHighlight?.(ghostKey(proposalId, row.index))}
                onBlur={() => onHighlight?.(null)}
            >
                <button
                    type="button"
                    className={clsx(
                        "flex flex-col w-full cursor-pointer items-start gap-2.5 py-2 text-left focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring overflow-hidden",
                        showActions &&
                            row.status === "pending" &&
                            "pr-[4.5rem]",
                    )}
                    data-row-key={`${proposalId}:${row.key}`}
                    onClick={() => {
                        onFocus?.();
                        openedFrom.current = `${proposalId}:${row.key}`;
                        setDetail({ proposalId, index: row.index });
                    }}
                >
                    <VerbChip verb={row.verb} done={row.status !== "pending"} />
                    <span className="flex min-w-0 flex-1 flex-col">
                        <span className="flex min-w-0 items-center gap-2 text-sm font-medium whitespace-normal text-wrap">
                            <span className="truncate" title={label}>
                                {label}
                            </span>
                            {row.stale ? (
                                <span className="shrink-0 rounded-full bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-medium uppercase tracking-wide text-amber-800 dark:text-amber-300">
                                    Stale
                                </span>
                            ) : null}
                            {row.status !== "pending" ? (
                                <span className="shrink-0 text-xs font-normal text-muted-foreground text-wrap">
                                    {row.status}
                                </span>
                            ) : null}
                        </span>
                        {row.change ? (
                            <span
                                className="text-wrap text-xs text-muted-foreground"
                                title={row.change}
                            >
                                {row.change}
                            </span>
                        ) : null}
                    </span>
                </button>
                {showActions && row.status === "pending" ? (
                    <ReviewOpActions
                        className="absolute top-1.5 right-2"
                        canAccept={row.canAccept}
                        needsConfirm={row.needsConfirm}
                        busy={busy}
                        label={label}
                        onAccept={() =>
                            void acceptRows(
                                proposal ?? emptySummary(proposalId),
                                diff,
                                [row],
                                row.title,
                            )
                        }
                        onReject={() => void rejectRows(proposalId, [row])}
                    />
                ) : null}
            </li>
        );
    }

    // Hooks must run on every render, so this sits above the early return.
    const detailOp = detail ? findOp(diffs, detail) : null;
    const fetchedNodes = useNodeSnapshots((known) =>
        detail && detailOp && diffs[detail.proposalId]
            ? unresolvedNodeIds(diffs[detail.proposalId], detailOp, known)
            : Object.values(diffs).flatMap((d) => [
                  ...unresolvedParentIds(d, known),
                  ...unresolvedRowIds(d, known),
              ]),
    );

    const fetchedNodeNames = new Map(
        [...fetchedNodes].map(([id, node]) => [id, node.name]),
    );

    // Focus follows the view: heading on entering detail, the opening row (or list heading) on leaving it.
    useLayoutEffect(() => {
        if (detailKey) {
            wasDetail.current = true;
            detailHeading.current?.focus();
            return;
        }
        if (!wasDetail.current) return;
        wasDetail.current = false;
        const key = openedFrom.current;
        const row = key
            ? Array.from(
                  listRef.current?.querySelectorAll<HTMLElement>(
                      "[data-row-key]",
                  ) ?? [],
              ).find((el) => el.dataset.rowKey === key)
            : null;
        (row ?? document.getElementById("review-heading"))?.focus();
    }, [detailKey]);

    const showSheet = open && (summaries.length > 0 || !!error);
    const presence = usePanelPresence(showSheet);
    if (!presence.mounted) return null;

    return (
        <RightRailPanel
            label="Review"
            railKind="review"
            exiting={presence.exiting}
            onPointerDown={() => {
                onFocus?.();
            }}
            onKeyDown={(event) => {
                if (event.key !== "Escape" || event.defaultPrevented) return;
                const action = reviewEscapeAction({
                    detailOpen: !!detail,
                    editingFocus: isEditableElement(
                        event.target as HTMLElement,
                    ),
                });
                if (action === "none") return;
                event.stopPropagation();
                if (action === "back") setDetail(null);
                else onClose?.();
            }}
        >
            {detail && detailOp ? (
                <div className="animate-in slide-in-from-right-4 flex min-h-0 flex-col gap-3 duration-200">
                    <div className="flex items-center gap-2">
                        <IconButton
                            label="Back to Review"
                            tooltip="Back (Esc)"
                            icon={ChevronLeft}
                            onClick={() => setDetail(null)}
                        />
                        <span className="text-base font-semibold">Review</span>
                        {changeSetLabel(
                            diffs[detail.proposalId]?.change_set,
                        ) ? (
                            <ChangeSetChip
                                value={changeSetLabel(
                                    diffs[detail.proposalId]?.change_set,
                                )}
                            />
                        ) : null}
                        <span className="ml-auto">
                            <PanelHeaderActions
                                onClose={onClose}
                                closeLabel="Close Review"
                                hideToggle
                            />
                        </span>
                    </div>
                    <div className="flex min-h-0 flex-col gap-2 overflow-y-auto">
                        {(() => {
                            const names = detailNames(
                                diffs[detail.proposalId],
                                fetchedNodes,
                            );
                            const head = proposalDetailHead(detailOp, names);
                            const rest = proposalDetailBlocks(
                                detailOp,
                                names,
                            ).slice(head.length);
                            const view = proposalDetailView(
                                diffs[detail.proposalId],
                                detailOp,
                                fetchedNodes,
                            );
                            return (
                                <>
                                    {head.map((block, i) => (
                                        <DetailBlockView
                                            key={i}
                                            block={block}
                                            headingRef={
                                                i === 0
                                                    ? detailHeading
                                                    : undefined
                                            }
                                        />
                                    ))}
                                    <ProposalVisual view={view} />
                                    {rest.length > 0 ? (
                                        <SheetSection
                                            id="review-full-details"
                                            title="Full details"
                                            open={fullDetailsOpen}
                                            onToggle={() =>
                                                setFullDetailsOpen((o) => !o)
                                            }
                                        >
                                            <div className="flex flex-col gap-2 text-xs">
                                                {rest.map((block, i) => (
                                                    <DetailBlockView
                                                        key={i}
                                                        block={block}
                                                    />
                                                ))}
                                            </div>
                                        </SheetSection>
                                    ) : null}
                                </>
                            );
                        })()}
                    </div>
                    {detailOp.status === "pending" ? (
                        <ReviewOpActions
                            label={
                                proposalRows(
                                    {
                                        ...diffs[detail.proposalId],
                                        operations: [detailOp],
                                    },
                                    fetchedNodeNames,
                                )[0]?.title ?? detailOp.node_id
                            }
                            canAccept={detailCanAccept(detailOp)}
                            needsConfirm={detailNeedsConfirm(detailOp)}
                            busy={busy}
                            onAccept={() =>
                                void run(async () => {
                                    await acceptOperation(
                                        detail.proposalId,
                                        detail.index,
                                        detailNeedsConfirm(detailOp),
                                    );
                                    recordAcceptance(
                                        detail.proposalId,
                                        diffs[detail.proposalId]?.summary,
                                        [detailOp],
                                        [detail.index],
                                    );
                                    setDetail(null);
                                    await reloadOne(
                                        detail.proposalId,
                                        setSummaries,
                                        setDiffs,
                                    );
                                })
                            }
                            onReject={() =>
                                void run(async () => {
                                    await rejectOperation(
                                        detail.proposalId,
                                        detail.index,
                                    );
                                    setDetail(null);
                                    await reloadOne(
                                        detail.proposalId,
                                        setSummaries,
                                        setDiffs,
                                    );
                                })
                            }
                        />
                    ) : null}
                </div>
            ) : (
                <>
                    <div
                        className="flex shrink-0 items-center justify-between gap-2"
                        onPointerDown={() => onFocus?.()}
                    >
                        <h2
                            id="review-heading"
                            tabIndex={-1}
                            className="text-base font-semibold outline-none focus-visible:outline-2 focus-visible:outline-ring"
                        >
                            Review{" "}
                            <span className="font-normal text-muted-foreground">
                                ({summaries.length})
                            </span>
                        </h2>
                        <PanelHeaderActions
                            onClose={onClose}
                            closeLabel="Close Review"
                            hideToggle
                        />
                    </div>
                    {error ? (
                        <p className="shrink-0 text-destructive">{error}</p>
                    ) : null}
                    <div
                        ref={listRef}
                        className="-mx-2 flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-2 pb-1"
                    >
                        {summaries.map((proposal) => {
                            const diff = diffs[proposal.proposal_id];
                            const rows = proposalRows(
                                diff ?? emptyDiff(proposal),
                                fetchedNodeNames,
                            );
                            const pending = rows.filter(
                                (row) => row.status === "pending",
                            ).length;
                            const origin = proposalOrigin(proposal.source);
                            const line = summarizeProposal(
                                diff ?? emptyDiff(proposal),
                            );
                            const sections = hierarchySections(
                                diff ?? emptyDiff(proposal),
                                fetchedNodeNames,
                            );
                            const title = proposal.unreadable
                                ? `Unreadable ${proposal.proposal_id}`
                                : proposal.summary ||
                                  `${proposal.source} ${proposal.proposal_id}`;
                            const changesId = `changes-${proposal.proposal_id}`;
                            const listOpen =
                                changesOpen[proposal.proposal_id] ??
                                rows.length <= 3;
                            const previewing =
                                previewOn(proposal.proposal_id);
                            return (
                                <SheetCard
                                    as="section"
                                    key={proposal.proposal_id}
                                    aria-labelledby={`proposal-title-${proposal.proposal_id}`}
                                >
                                    <header className="flex flex-col gap-2 p-3">
                                        <div className="flex items-start justify-between gap-2">
                                            <h3
                                                id={`proposal-title-${proposal.proposal_id}`}
                                                className="min-w-0 text-sm leading-snug font-semibold break-words whitespace-normal"
                                            >
                                                {title}
                                            </h3>
                                            <div className="flex shrink-0 items-center gap-1">
                                                {proposal.unreadable ? (
                                                    <IconButton
                                                        label={`Delete ${proposal.proposal_id}`}
                                                        icon={Trash2}
                                                        tone="danger"
                                                        disabled={busy}
                                                        onClick={() =>
                                                            void run(
                                                                async () => {
                                                                    await deleteProposal(
                                                                        proposal.proposal_id,
                                                                    );
                                                                    setSummaries(
                                                                        (
                                                                            current,
                                                                        ) =>
                                                                            current.filter(
                                                                                (
                                                                                    item,
                                                                                ) =>
                                                                                    item.proposal_id !==
                                                                                    proposal.proposal_id,
                                                                            ),
                                                                    );
                                                                },
                                                            )
                                                        }
                                                    />
                                                ) : pending > 0 ? (
                                                    <>
                                                        <IconButton
                                                            label={`Preview ${truncateLabel(title)} on the canvas`}
                                                            tooltip="Preview on canvas"
                                                            icon={
                                                                previewing
                                                                    ? Eye
                                                                    : EyeOff
                                                            }
                                                            pressed={previewing}
                                                            onClick={() => {
                                                                if (
                                                                    previewId ===
                                                                    proposal.proposal_id
                                                                ) {
                                                                    // Already previewing by choice: this turns it off.
                                                                    setPreviewId(
                                                                        null,
                                                                    );
                                                                    return;
                                                                }
                                                                setPreviewId(
                                                                    proposal.proposal_id,
                                                                );
                                                                if (diff)
                                                                    onPreviewRequest?.(
                                                                        diff,
                                                                    );
                                                            }}
                                                        />
                                                        <IconButton
                                                            id={`accept-all-${proposal.proposal_id}`}
                                                            label={`Accept all changes in ${truncateLabel(title)}`}
                                                            tooltip="Accept all"
                                                            icon={ListChecks}
                                                            disabled={busy}
                                                            onClick={() => {
                                                                const plan =
                                                                    acceptAllPlan(
                                                                        rows,
                                                                    );
                                                                // Stale operations are skipped by accept-all: say so before it runs.
                                                                if (
                                                                    plan.skip >
                                                                    0
                                                                ) {
                                                                    setAllPrompt(
                                                                        proposal.proposal_id,
                                                                    );
                                                                    return;
                                                                }
                                                                void runAcceptAll(
                                                                    proposal,
                                                                    diff,
                                                                );
                                                            }}
                                                        />
                                                        <IconButton
                                                            label={`Reject all changes in ${truncateLabel(title)}`}
                                                            tooltip="Reject all"
                                                            icon={X}
                                                            tone="danger"
                                                            disabled={busy}
                                                            onClick={() =>
                                                                void run(
                                                                    async () => {
                                                                        await rejectAll(
                                                                            proposal.proposal_id,
                                                                        );
                                                                        await reloadOne(
                                                                            proposal.proposal_id,
                                                                            setSummaries,
                                                                            setDiffs,
                                                                        );
                                                                    },
                                                                )
                                                            }
                                                        />
                                                    </>
                                                ) : null}
                                            </div>
                                        </div>
                                        {proposal.error ? (
                                            <p className="text-xs text-destructive">
                                                {proposal.error}
                                            </p>
                                        ) : proposal.unreadable ? null : (
                                            <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                                                <Chip
                                                    tone={
                                                        origin === "You"
                                                            ? "muted"
                                                            : "primary"
                                                    }
                                                >
                                                    {origin}
                                                </Chip>
                                                {changeSetLabel(
                                                    proposal.change_set,
                                                ) ? (
                                                    <ChangeSetChip
                                                        value={changeSetLabel(
                                                            proposal.change_set,
                                                        )}
                                                    />
                                                ) : null}
                                                {proposal.caused_by ? (
                                                    <Chip>answers {proposal.caused_by}</Chip>
                                                ) : null}
                                                {/* Id and age wrap together, never leaving a lone separator. */}
                                                <span className="inline-flex items-center gap-1.5 whitespace-nowrap">
                                                    <code
                                                        className="font-mono text-[11px]"
                                                        title="Proposal id"
                                                    >
                                                        {proposal.proposal_id}
                                                    </code>
                                                    {proposalAge(
                                                        proposal.created_at,
                                                    ) ? (
                                                        <>
                                                            <span aria-hidden>
                                                                ·
                                                            </span>
                                                            <time
                                                                dateTime={
                                                                    proposal.created_at
                                                                }
                                                                title={proposalTimestamp(
                                                                    proposal.created_at,
                                                                )}
                                                            >
                                                                {proposalAge(
                                                                    proposal.created_at,
                                                                )}
                                                            </time>
                                                        </>
                                                    ) : null}
                                                </span>
                                            </p>
                                        )}
                                        {line.staleCount > 0 ? (
                                            <p className="flex items-center gap-1.5 text-xs font-medium text-amber-800 dark:text-amber-300">
                                                <TriangleAlert
                                                    className="size-3.5 shrink-0"
                                                    aria-hidden
                                                />
                                                {line.staleCount} out of date
                                            </p>
                                        ) : null}
                                        {allPrompt === proposal.proposal_id ? (
                                            <AcceptAllPrompt
                                                plan={acceptAllPlan(rows)}
                                                busy={busy}
                                                onCancel={() => {
                                                    setAllPrompt(null);
                                                    document
                                                        .getElementById(
                                                            `accept-all-${proposal.proposal_id}`,
                                                        )
                                                        ?.focus();
                                                }}
                                                onReviewOne={() => {
                                                    setAllPrompt(null);
                                                    setChangesOpen(
                                                        (current) => ({
                                                            ...current,
                                                            [proposal.proposal_id]: true,
                                                        }),
                                                    );
                                                }}
                                                onConfirm={() => {
                                                    setAllPrompt(null);
                                                    void runAcceptAll(
                                                        proposal,
                                                        diff,
                                                    );
                                                }}
                                            />
                                        ) : null}
                                    </header>
                                    {skipped[proposal.proposal_id]?.length ? (
                                        <p
                                            role="status"
                                            className="px-3 pb-2 text-xs text-amber-700 dark:text-amber-400"
                                        >
                                            Skipped{" "}
                                            {skipped[proposal.proposal_id]
                                                .map(
                                                    (op) =>
                                                        `${op.node_id || op.op} (${op.reason})`,
                                                )
                                                .join(", ")}
                                        </p>
                                    ) : null}
                                    {proposal.unreadable ? null : (
                                        <div className="px-2 pb-2">
                                            <SheetSection
                                                nested
                                                id={changesId}
                                                title={`Changes (${rows.length})`}
                                                open={listOpen}
                                                onToggle={() =>
                                                    setChangesOpen(
                                                        (current) => ({
                                                            ...current,
                                                            [proposal.proposal_id]:
                                                                !listOpen,
                                                        }),
                                                    )
                                                }
                                            >
                                                <div className="flex flex-col gap-3">
                                                    {sections.map((section) => (
                                                        <section
                                                            key={section.key}
                                                            aria-labelledby={`sec-${proposal.proposal_id}-${section.key}`}
                                                            className="flex flex-col gap-1.5"
                                                        >
                                                            <h4
                                                                id={`sec-${proposal.proposal_id}-${section.key}`}
                                                                className="text-[11px] font-medium tracking-wider text-muted-foreground uppercase"
                                                            >
                                                                {section.title}
                                                            </h4>
                                                            <ul className="flex flex-col">
                                                                {section.items.map(
                                                                    (item) =>
                                                                        renderRow(
                                                                            proposal.proposal_id,
                                                                            diff,
                                                                            item,
                                                                            true,
                                                                        ),
                                                                )}
                                                            </ul>
                                                        </section>
                                                    ))}
                                                </div>
                                            </SheetSection>
                                        </div>
                                    )}
                                </SheetCard>
                            );
                        })}
                    </div>
                </>
            )}
        </RightRailPanel>
    );
}

// Accent text that holds 4.5:1 on the primary tint in light mode; the dark primary already does.
const accentText =
    "text-[color-mix(in_oklab,var(--primary)_75%,black)] dark:text-primary";

const buttonBase =
    "inline-flex min-h-8 flex-1 items-center justify-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50";
const primaryButton = clsx(
    buttonBase,
    "bg-primary text-primary-foreground hover:opacity-90",
);
const outlineButton = clsx(
    buttonBase,
    "border border-border bg-card hover:bg-accent",
);

const VERB_STYLE: Record<RowVerb, string> = {
    Create: "bg-emerald-500/15 text-emerald-800 dark:text-emerald-300",
    Update: "bg-sky-500/15 text-sky-800 dark:text-sky-300",
    Delete: "bg-red-500/15 text-red-800 dark:text-red-300",
    Connect: "bg-violet-500/15 text-violet-800 dark:text-violet-300",
    "Remove connection": "bg-red-500/15 text-red-800 dark:text-red-300",
    Rules: "bg-amber-500/15 text-amber-900 dark:text-amber-300",
    Rename: "bg-sky-500/15 text-sky-800 dark:text-sky-300",
    Other: "bg-muted text-muted-foreground",
};

// Related proposals share a change set; it is shown as a labelled chip, not bare text.
function ChangeSetChip({ value }: { value: string }) {
    return (
        <span
            className="inline-flex max-w-full items-center gap-1 rounded-full border border-border px-1.5 py-0.5 text-[10px] font-medium text-foreground/80"
            title={`Change set: ${value}`}
        >
            <span className="uppercase tracking-wide text-muted-foreground">
                Change set
            </span>
            <span className="truncate font-mono text-[11px]">{value}</span>
        </span>
    );
}

function AcceptAllPrompt({
    plan,
    busy,
    onConfirm,
    onCancel,
    onReviewOne,
}: {
    plan: ReturnType<typeof acceptAllPlan>;
    busy: boolean;
    onConfirm: () => void;
    onCancel: () => void;
    onReviewOne: () => void;
}) {
    return (
        <div
            role="group"
            aria-label="Confirm accept all"
            className="flex flex-col gap-2 rounded-lg border border-amber-500/50 bg-amber-500/10 p-2.5 text-xs"
            onKeyDown={(event) => {
                if (event.key !== "Escape") return;
                event.stopPropagation();
                onCancel();
            }}
        >
            <p className="flex items-start gap-1.5 font-medium text-amber-900 dark:text-amber-200">
                <TriangleAlert
                    className="mt-0.5 size-3.5 shrink-0"
                    aria-hidden
                />
                {plan.warning}
            </p>
            <div className="flex flex-wrap gap-2">
                {plan.apply > 0 ? (
                    <button
                        type="button"
                        autoFocus
                        className={primaryButton}
                        disabled={busy}
                        onClick={onConfirm}
                    >
                        Accept the other {plan.apply}
                    </button>
                ) : (
                    <button
                        type="button"
                        autoFocus
                        className={primaryButton}
                        onClick={onReviewOne}
                    >
                        Review individually
                    </button>
                )}
                <button
                    type="button"
                    className={outlineButton}
                    onClick={onCancel}
                >
                    Cancel
                </button>
            </div>
        </div>
    );
}

function VerbChip({ verb, done }: { verb: RowVerb; done?: boolean }) {
    return (
        <span
            className={clsx(
                "mt-0.5 inline-flex min-w-[3.75rem] shrink-0 text-center justify-center rounded-full px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide",
                VERB_STYLE[verb],
                done && "opacity-50",
            )}
        >
            {verb}
        </span>
    );
}

function emptySummary(id: string): ProposalSummary {
    return { proposal_id: id, unreadable: false };
}

function DetailBlockView({
    block,
    headingRef,
}: {
    block: ReturnType<typeof proposalDetailBlocks>[number];
    headingRef?: Ref<HTMLHeadingElement>;
}) {
    if (block.kind === "heading") {
        const Heading = block.level === 4 ? "h4" : "h3";
        return (
            <Heading
                ref={headingRef}
                tabIndex={headingRef ? -1 : undefined}
                className="text-sm font-semibold outline-none focus-visible:outline-2 focus-visible:outline-ring"
            >
                {block.text}
            </Heading>
        );
    }
    if (block.kind === "list") {
        const items = (list: string[]) => (
            <ul className="list-disc pl-4">
                {list.map((item, i) => (
                    <li key={i}>{item}</li>
                ))}
            </ul>
        );
        return (
            <div className="text-xs">
                <p className="font-medium text-foreground/70">{block.label}</p>
                {block.before.length > 0 ? (
                    <div className="text-foreground/60 line-through">
                        {items(block.before)}
                    </div>
                ) : null}
                {block.after.length > 0 ? (
                    <div className="text-foreground">{items(block.after)}</div>
                ) : (
                    <p className="text-foreground">→ (none)</p>
                )}
            </div>
        );
    }
    if (block.kind === "line") {
        return <p className="text-xs text-foreground/80">{block.text}</p>;
    }
    if (block.kind === "pair") {
        return (
            <div className="text-xs">
                <p className="font-medium text-foreground/70">{block.label}</p>
                <p className="text-foreground/60">{block.before}</p>
                <p className="text-foreground">→ {block.after}</p>
            </div>
        );
    }
    return (
        <div className="text-xs">
            <p className="font-medium text-foreground/70">{block.label}</p>
            {block.before ? (
                <pre className="mt-1 max-h-32 overflow-auto rounded border border-foreground/15 bg-foreground/5 p-2 font-mono text-[11px] whitespace-pre-wrap">
                    {block.before}
                </pre>
            ) : null}
            <pre className="mt-1 max-h-48 overflow-auto rounded border border-foreground/15 bg-foreground/5 p-2 font-mono text-[11px] whitespace-pre-wrap">
                {block.after}
            </pre>
        </div>
    );
}

function findOp(
    diffs: Record<string, ProposalDiff>,
    detail: DetailSelection,
): OpDiff | null {
    const proposal = diffs[detail.proposalId];
    if (!proposal) return null;
    return proposal.operations.find((op) => op.index === detail.index) ?? null;
}

function emptyDiff(proposal: ProposalSummary): ProposalDiff {
    return {
        proposal_id: proposal.proposal_id,
        created_at: proposal.created_at ?? "",
        source: proposal.source ?? "",
        summary: proposal.summary,
        operations: [],
    };
}

async function reloadOne(
    id: string,
    setSummaries: (
        value:
            | ProposalSummary[]
            | ((current: ProposalSummary[]) => ProposalSummary[]),
    ) => void,
    setDiffs: (
        value:
            | Record<string, ProposalDiff>
            | ((
                  current: Record<string, ProposalDiff>,
              ) => Record<string, ProposalDiff>),
    ) => void,
) {
    const { proposals } = await listProposals();
    setSummaries(proposals);
    const still = proposals.find(
        (proposal) => proposal.proposal_id === id && !proposal.unreadable,
    );
    if (!still) {
        setDiffs((current) => {
            const next = { ...current };
            delete next[id];
            return next;
        });
        return;
    }
    const diff = await getProposal(id);
    setDiffs((current) => ({ ...current, [id]: diff }));
}
