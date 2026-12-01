import { useCallback, useEffect, useId, useRef, useState, type RefObject } from "react";
import { getBuildOrder, getFindings, postLedger, putGate, updateNode, type BuildOrder, type LedgerDecision, type LedgerFinding } from "../api";
import { blockingText, buildInbox, labelWithId, openBlockersByNode, readyToMarkDone, type InboxRow } from "../inbox";
import { Overlay } from "./overlay";
import { CloseButton } from "./shortcuts-dialog";
import { sheetButtonClass } from "./method-sheet";

const inputClass = "min-w-0 flex-1 rounded-[10px] border border-border bg-background px-2 py-1 text-sm focus-visible:outline-2 focus-visible:outline-ring";

// The human inbox: everything waiting on a person, most blocking first, with the action in place.
// Functional first cut; styling is finalised separately.
export function InboxSheet({
    onClose,
    returnFocusRef,
    version = 0,
}: {
    onClose: () => void;
    returnFocusRef?: RefObject<HTMLElement | null>;
    version?: number;
}) {
    const titleId = useId();
    const closeRef = useRef<HTMLButtonElement>(null);
    const [plan, setPlan] = useState<BuildOrder | null>(null);
    const [findings, setFindings] = useState<LedgerFinding[]>([]);
    const [decisions, setDecisions] = useState<LedgerDecision[]>([]);
    const [error, setError] = useState("");
    const [loading, setLoading] = useState(true);
    const [reload, setReload] = useState(0);
    // Per-row action error and, for a refused done, the override reason being typed.
    const [rowError, setRowError] = useState<Record<string, string>>({});
    const [drafts, setDrafts] = useState<Record<string, string>>({});

    const load = useCallback((signal: AbortSignal) => {
        return Promise.all([getBuildOrder(undefined, signal), getFindings(signal)])
            .then(([p, f]) => {
                setPlan(p);
                setFindings(f.findings);
                setDecisions(f.decisions);
                setError("");
                setLoading(false);
            })
            .catch((err) => {
                if (signal.aborted) return;
                setError(err instanceof Error ? err.message : "could not load the inbox");
                setLoading(false);
            });
    }, []);

    useEffect(() => {
        const ac = new AbortController();
        void load(ac.signal);
        return () => ac.abort();
    }, [load, version, reload]);

    const rows = buildInbox({ plan, findings, decisions });
    const ready = readyToMarkDone(rows, openBlockersByNode(findings, decisions));

    async function act(key: string, fn: () => Promise<unknown>) {
        setRowError((e) => ({ ...e, [key]: "" }));
        try {
            await fn();
            setReload((n) => n + 1);
        } catch (err) {
            setRowError((e) => ({ ...e, [key]: err instanceof Error ? err.message : "that did not work" }));
        }
    }

    function markDone(row: InboxRow) {
        const override = drafts[row.key]?.trim();
        void act(row.key, () => updateNode(row.nodeId, { status: "done", ...(override ? { override } : {}) }));
    }

    async function markAllReady() {
        for (const id of ready) {
            await act(`review:${id}`, () => updateNode(id, { status: "done" }));
        }
    }

    function renderRow(row: InboxRow) {
        const label = labelWithId(row.nodeName, row.nodeId);
        const blocking = blockingText(row.blocks);
        const draft = drafts[row.key] ?? "";
        const setDraft = (v: string) => setDrafts((d) => ({ ...d, [row.key]: v }));
        const err = rowError[row.key];
        return (
            <li key={row.key} className="rounded-[14px] border border-border bg-card p-3 text-sm">
                <p className="break-words font-medium">
                    {row.kind === "finding" ? `Finding [${row.finding.severity}] on ${label}` : null}
                    {row.kind === "decision" ? `Decision for ${label}` : null}
                    {row.kind === "review" ? `Needs review: ${label}` : null}
                    {row.kind === "gate" ? `Gate (${row.gateKind}) on ${label}` : null}
                </p>
                {blocking ? <p className="text-xs text-muted-foreground">{blocking}</p> : null}
                {row.kind === "finding" ? (
                    <>
                        <p className="mt-1 break-words">{row.finding.text}</p>
                        {row.finding.location ? <p className="text-xs text-muted-foreground">{row.finding.location}</p> : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <button type="button" className={sheetButtonClass} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: row.finding.id, status: "resolved", by: "ui" }))}>
                                Resolve
                            </button>
                            <input aria-label={`Reason to waive finding on ${label}`} className={inputClass} placeholder="Reason to waive" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            <button type="button" className={sheetButtonClass} disabled={!draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: row.finding.id, status: "waived", reason: draft.trim(), by: "ui" }))}>
                                Waive
                            </button>
                        </div>
                    </>
                ) : null}
                {row.kind === "decision" ? (
                    <>
                        <p className="mt-1 break-words">{row.decision.question}</p>
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <input aria-label={`Answer for ${label}`} className={inputClass} placeholder="Your answer" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            <button type="button" className={sheetButtonClass} disabled={!draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "decision_answer", ref: row.decision.id, answer: draft.trim(), by: "ui" }))}>
                                Answer
                            </button>
                        </div>
                    </>
                ) : null}
                {row.kind === "gate" ? (
                    <>
                        {row.note ? <p className="mt-1 break-words">{row.note}</p> : null}
                        <div className="mt-2">
                            <button type="button" className={sheetButtonClass} onClick={() => void act(row.key, () => putGate(row.nodeId, row.gateIndex, true))}>
                                Mark done
                            </button>
                        </div>
                    </>
                ) : null}
                {row.kind === "review" ? (
                    <div className="mt-2 flex flex-wrap items-center gap-2">
                        <button type="button" className={sheetButtonClass} onClick={() => markDone(row)}>
                            Mark done
                        </button>
                        {err ? (
                            <input aria-label={`Override reason for ${label}`} className={inputClass} placeholder="Override reason (recorded)" value={draft} onChange={(e) => setDraft(e.target.value)} />
                        ) : null}
                    </div>
                ) : null}
                {err ? (
                    <p role="alert" className="mt-1 text-xs break-words text-destructive">
                        {err}
                    </p>
                ) : null}
            </li>
        );
    }

    return (
        <Overlay variant="sheet" labelledBy={titleId} onClose={onClose} returnFocusRef={returnFocusRef} initialFocusRef={closeRef}>
            <div className="flex items-center justify-between gap-2 border-b border-border px-5 py-3">
                <h2 id={titleId} className="text-base font-semibold">
                    Inbox
                </h2>
                <CloseButton label="Close inbox" onClick={onClose} buttonRef={closeRef} />
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">
                <p className="text-sm text-muted-foreground">What is waiting on you, most blocking first. Done is refused while a blocker finding or open decision stands, unless you give a reason.</p>
                <div className="mt-3 flex flex-wrap items-center gap-3">
                    <p role={error ? "alert" : "status"} aria-live={error ? "assertive" : "polite"} className={`text-sm font-medium ${error ? "text-destructive" : ""}`}>
                        {error ? error : loading ? "Loading inbox" : rows.length === 0 ? "Nothing is waiting on you." : `${rows.length} item${rows.length === 1 ? "" : "s"} waiting`}
                    </p>
                    <button type="button" className={sheetButtonClass} onClick={() => setReload((n) => n + 1)}>
                        Refresh
                    </button>
                    {ready.length > 0 ? (
                        <button type="button" className={sheetButtonClass} onClick={() => void markAllReady()}>
                            Mark {ready.length} ready node{ready.length === 1 ? "" : "s"} done
                        </button>
                    ) : null}
                </div>
                <ul className="mt-4 flex flex-col gap-2">{rows.map(renderRow)}</ul>
            </div>
        </Overlay>
    );
}
