import { useCallback, useEffect, useId, useRef, useState, type RefObject } from "react";
import { getBuildOrder, getFindings, postLedger, putGate, updateNode, type BuildOrder, type LedgerDecision, type LedgerFinding } from "../api";
import { blockingText, buildInbox, isGateRefusal, labelWithId, parseRefusal, readyToMarkDone, type InboxRow } from "../inbox";
import { AcceptedNotice } from "./accepted-notice";
import { Notice } from "./notice";
import { RefreshButton } from "./refresh-button";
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
    const [doneBlockers, setDoneBlockers] = useState<Record<string, string[]>>({});
    const [textStale, setTextStale] = useState<Record<string, string[]>>({});
    // Rows with an action in flight (buttons are disabled so a double click cannot append twice),
    // and rows whose done was refused by the gate (the only ones offered an override reason).
    const [pending, setPending] = useState<Set<string>>(new Set());
    const [refused, setRefused] = useState<Set<string>>(new Set());
    const statusRef = useRef<HTMLParagraphElement>(null);
    const [alert, setAlert] = useState("");
    const [error, setError] = useState("");
    const [loading, setLoading] = useState(true);
    const [reload, setReload] = useState(0);
    // Per-row action error and, for a refused done, the override reason being typed.
    const [rowError, setRowError] = useState<Record<string, string>>({});
    const [drafts, setDrafts] = useState<Record<string, string>>({});

    const load = useCallback((signal: AbortSignal) => {
        return Promise.all([getBuildOrder(undefined, signal), getFindings(signal)])
            .then(([p, f]) => {
                if (signal.aborted) return;
                setPlan(p);
                setFindings(f.findings);
                setDecisions(f.decisions);
                setDoneBlockers(f.done_blockers ?? {});
                setTextStale(f.text_stale ?? {});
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

    const rows = buildInbox({ plan, findings, decisions, doneBlockers, textStale });
    const ready = readyToMarkDone(rows);

    // Runs one action for a row. Returns whether it worked. The row disappears on success, so
    // focus moves to the status line (inside the dialog) instead of falling to the page.
    async function act(key: string, fn: () => Promise<unknown>): Promise<boolean> {
        setPending((p) => new Set(p).add(key));
        setRowError((e) => ({ ...e, [key]: "" }));
        try {
            await fn();
            setReload((n) => n + 1);
            statusRef.current?.focus();
            return true;
        } catch (err) {
            const message = err instanceof Error ? err.message : "that did not work";
            setRowError((e) => ({ ...e, [key]: message }));
            if (isGateRefusal(message)) setRefused((r) => new Set(r).add(key));
            return false;
        } finally {
            setPending((p) => {
                const next = new Set(p);
                next.delete(key);
                return next;
            });
        }
    }

    function markDone(row: InboxRow) {
        const override = drafts[row.key]?.trim();
        void act(row.key, () => updateNode(row.nodeId, { status: "done", ...(override ? { override } : {}) }));
    }

    const [bulkBusy, setBulkBusy] = useState(false);
    async function markAllReady() {
        if (bulkBusy) return;
        setBulkBusy(true);
        setAlert("");
        let failed = 0;
        for (const id of ready) {
            if (!(await act(`review:${id}`, () => updateNode(id, { status: "done" })))) failed++;
        }
        if (failed > 0) setAlert(`${failed} node${failed === 1 ? "" : "s"} could not be marked done; see the rows below.`);
        setBulkBusy(false);
    }

    function renderRow(row: InboxRow) {
        const label = labelWithId(row.nodeName, row.nodeId);
        const blocking = blockingText(row.blocks);
        const draft = drafts[row.key] ?? "";
        const setDraft = (v: string) => setDrafts((d) => ({ ...d, [row.key]: v }));
        const err = rowError[row.key];
        const busy = pending.has(row.key);
        const headingId = `${titleId}-${row.key}`;
        const refusal = err ? parseRefusal(err) : null;
        return (
            <li key={row.key} aria-labelledby={headingId} className="rounded-[14px] border border-border bg-card p-3 text-sm shadow">
                {blocking ? <p className="mb-1 text-xs font-semibold">{blocking.charAt(0).toUpperCase() + blocking.slice(1)}</p> : null}
                <p id={headingId} className="break-words font-medium">
                    {row.kind === "finding" ? `Finding [${row.finding.severity}] on ${label}` : null}
                    {row.kind === "decision" ? `Decision for ${label}` : null}
                    {row.kind === "review" ? `Needs review: ${label}` : null}
                    {row.kind === "gate" ? `Gate (${row.gateKind}) on ${label}` : null}
                    {row.kind === "sync" ? `Text out of date: ${label}` : null}
                </p>
                {row.kind === "finding" ? (
                    <>
                        <p className="mt-1 break-words text-muted-foreground">{row.finding.text}</p>
                        {row.finding.location ? <p className="text-xs text-muted-foreground">{row.finding.location}</p> : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <button type="button" aria-label={`Resolve finding on ${label}`} disabled={busy} className={sheetButtonClass} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: row.finding.id, status: "resolved", by: "ui" }))}>
                                Resolve
                            </button>
                            <input aria-label={`Reason to waive finding on ${label}`} className={inputClass} placeholder="Reason to waive" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            <button type="button" aria-label={`Waive finding on ${label}`} className={sheetButtonClass} disabled={busy || !draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: row.finding.id, status: "waived", reason: draft.trim(), by: "ui" }))}>
                                Waive
                            </button>
                        </div>
                    </>
                ) : null}
                {row.kind === "decision" ? (
                    <>
                        <p className="mt-1 break-words text-muted-foreground">{row.decision.question}</p>
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <input aria-label={`Answer for ${label}`} className={inputClass} placeholder="Your answer" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            <button type="button" aria-label={`Answer decision for ${label}`} className={sheetButtonClass} disabled={busy || !draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "decision_answer", ref: row.decision.id, answer: draft.trim(), by: "ui" }))}>
                                Answer
                            </button>
                        </div>
                    </>
                ) : null}
                {row.kind === "sync" ? (
                    <p className="mt-1 break-words text-muted-foreground">
                        A recorded finding or decision (ledger {row.recordIds.join(", ")}) says this node&apos;s spec or contract must change. It clears when the text is edited. Agents are warned not to trust it until then.
                    </p>
                ) : null}
                {row.kind === "gate" ? (
                    <>
                        {row.note ? <p className="mt-1 break-words text-muted-foreground">{row.note}</p> : null}
                        <div className="mt-2">
                            <button type="button" aria-label={`Mark ${row.gateKind} gate done on ${label}`} disabled={busy} className={sheetButtonClass} onClick={() => void act(row.key, () => putGate(row.nodeId, row.gateIndex, true))}>
                                Mark done
                            </button>
                        </div>
                    </>
                ) : null}
                {row.kind === "review" ? (
                    <>
                        {row.blockers.length > 0 && !refusal ? (
                            <Notice tone="warning" title="Done is blocked">
                                <ul className="list-disc pl-4">
                                    {row.blockers.map((b) => (
                                        <li key={b}>{b}</li>
                                    ))}
                                </ul>
                            </Notice>
                        ) : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            {row.blockers.some((b) => b.startsWith("review is required")) ? (
                                <button
                                    type="button"
                                    aria-label={`Approve ${label}`}
                                    disabled={busy}
                                    className={sheetButtonClass}
                                    onClick={() => void act(row.key, () => postLedger({ kind: "review", node_id: row.nodeId, verdict: "approve", by: "ui" }))}
                                >
                                    Approve
                                </button>
                            ) : null}
                            {refused.has(row.key) ? (
                                <input aria-label={`Override reason for ${label}`} className={inputClass} placeholder="Reason to override the gate (recorded)" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            ) : null}
                            <button
                                type="button"
                                aria-label={`Mark ${label} done${refused.has(row.key) ? " with override" : ""}`}
                                disabled={busy || (refused.has(row.key) && !draft.trim())}
                                className={sheetButtonClass}
                                onClick={() => markDone(row)}
                            >
                                {refused.has(row.key) ? "Mark done with override" : "Mark done"}
                            </button>
                        </div>
                    </>
                ) : null}
                {refusal ? (
                    <Notice tone="error" title="Not marked done" role="alert">
                        <ul className="list-disc pl-4">
                            {refusal.reasons.map((r) => (
                                <li key={r}>{r}</li>
                            ))}
                        </ul>
                        {refusal.override ? <p className="mt-1">To proceed anyway, enter an override reason. It is recorded.</p> : null}
                    </Notice>
                ) : err ? (
                    <Notice tone="error" title="That did not work" role="alert">
                        {err}
                    </Notice>
                ) : null}
            </li>
        );
    }

    return (
        <Overlay variant="sheet" labelledBy={titleId} onClose={onClose} returnFocusRef={returnFocusRef} initialFocusRef={closeRef}>
            <div className="flex items-center justify-between gap-2 border-b border-border px-5 py-3">
                <h2 id={titleId} className="text-base font-semibold">
                    Inbox{loading || error ? null : <span className="font-normal text-muted-foreground"> ({rows.length} waiting)</span>}
                </h2>
                <div className="flex items-center gap-1">
                    <RefreshButton label="Refresh inbox" onClick={() => setReload((n) => n + 1)} />
                    <CloseButton label="Close inbox" onClick={onClose} buttonRef={closeRef} />
                </div>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto bg-background px-5 py-4">
                <p className="text-sm text-muted-foreground">What is waiting on you, most blocking first. Done is refused while a blocker finding or open decision stands, a required review is missing, or verify evidence is missing; you can override with a recorded reason.</p>
                <p ref={statusRef} tabIndex={-1} role="status" aria-live="polite" className={loading || rows.length === 0 ? "mt-3 text-sm font-medium outline-none" : "sr-only"}>
                    {loading ? "Loading inbox" : error ? "" : rows.length === 0 ? "Nothing is waiting on you." : `${rows.length} item${rows.length === 1 ? "" : "s"} waiting`}
                </p>
                {error ? (
                    <Notice tone="error" title="Could not load the inbox" role="alert">
                        {error}
                    </Notice>
                ) : null}
                {alert ? (
                    <Notice tone="error" title="Some nodes were not marked done" role="alert">
                        {alert}
                    </Notice>
                ) : null}
                {ready.length > 0 ? (
                    <button type="button" disabled={bulkBusy} className={`${sheetButtonClass} mt-3 bg-card`} onClick={() => void markAllReady()}>
                        Mark {ready.length} ready node{ready.length === 1 ? "" : "s"} done
                    </button>
                ) : null}
                <ul className="mt-3 flex flex-col gap-3">{rows.map(renderRow)}</ul>
                <AcceptedNotice version={version + reload} />
            </div>
        </Overlay>
    );
}
