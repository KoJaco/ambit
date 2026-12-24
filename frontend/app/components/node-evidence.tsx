import { useEffect, useRef, useState, type FormEvent } from "react";
import { getLedger, getReadiness, postLedger, promoteReport, type RequestView, type LedgerRecord, type LedgerSummary, type Readiness, type ReadinessLine } from "../api";
import { LINE_STATE_LABEL, VERIFY_LABEL, actorLabel, canAcknowledge, contractNote, reportsOf, requestIsClosed, requestsOf, selfReportedNote, evidenceSummary, lineAgeNote, lineTitle, observedLines } from "../evidence";
import { sheetButtonClass } from "./method-sheet";

// Hook: the node's ledger summary and records, refetched when `version` changes.
export function useNodeLedger(nodeId: string, version: number) {
    const [data, setData] = useState<{ records: LedgerRecord[]; summary?: LedgerSummary } | null>(null);
    const [error, setError] = useState("");
    useEffect(() => {
        const ac = new AbortController();
        getLedger(nodeId, ac.signal)
            .then((d) => {
                setData(d);
                setError("");
            })
            .catch((err) => {
                if (!ac.signal.aborted) setError(err instanceof Error ? err.message : "could not load the ledger");
            });
        return () => ac.abort();
    }, [nodeId, version]);
    return { data, error };
}

// Hook: the node's readiness (evidence lines with commit and staleness), refetched when `version` changes.
export function useNodeReadiness(nodeId: string, version: number) {
    const [data, setData] = useState<Readiness | null>(null);
    const [error, setError] = useState("");
    useEffect(() => {
        const ac = new AbortController();
        getReadiness(nodeId, ac.signal)
            .then((d) => {
                setData(d);
                setError("");
            })
            .catch((err) => {
                if (!ac.signal.aborted) setError(err instanceof Error ? err.message : "could not load readiness");
            });
        return () => ac.abort();
    }, [nodeId, version]);
    return { data, error };
}

const lineStateClass = (state: ReadinessLine["state"], stale?: boolean) =>
    state === "fail" ? "text-destructive" : stale ? "text-destructive" : state === "pass" ? "" : "text-muted-foreground italic";

// One observed piece of evidence: what, its state in words, when it was taken and whether the
// code has changed since. Stale lines can be acknowledged with a reason; a failure cannot.
function ReadinessRow({ line, onAcknowledged }: { line: ReadinessLine; onAcknowledged: () => void }) {
    const [open, setOpen] = useState(false);
    const [reason, setReason] = useState("");
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState("");
    const [done, setDone] = useState(false);
    const inputRef = useRef<HTMLInputElement>(null);
    const openRef = useRef<HTMLButtonElement>(null);
    const rowRef = useRef<HTMLLIElement>(null);
    const note = lineAgeNote(line);
    useEffect(() => {
        if (open) inputRef.current?.focus();
    }, [open]);
    function close(returnFocus: boolean) {
        setOpen(false);
        if (returnFocus) requestAnimationFrame(() => openRef.current?.focus());
    }
    async function acknowledge(e: FormEvent) {
        e.preventDefault();
        if (!reason.trim()) return;
        setBusy(true);
        setErr("");
        try {
            await postLedger({ kind: "acknowledge", ref: line.record_id ?? "", reason: reason.trim(), by: "ui" });
            setOpen(false);
            setReason("");
            setDone(true);
            onAcknowledged();
            requestAnimationFrame(() => rowRef.current?.focus());
        } catch (e) {
            setErr(e instanceof Error ? e.message : "could not acknowledge");
        } finally {
            setBusy(false);
        }
    }
    return (
        <li ref={rowRef} tabIndex={-1} className="break-words text-xs outline-none focus-visible:outline-2 focus-visible:outline-ring">
            <span className="font-medium">{lineTitle(line)}</span>:{" "}
            <span className={lineStateClass(line.state, line.stale)}>{LINE_STATE_LABEL[line.state]}</span>
            {line.stale ? <span className="ml-1 rounded-full border border-destructive px-1.5 text-destructive">stale</span> : null}
            {line.kind === "contract" ? <span className="block text-muted-foreground">{contractNote(line)}</span> : null}
            {line.self_reported ? <span className="ml-1 rounded-full border border-border px-1.5 text-muted-foreground">self-reported</span> : null}
            {note ? <span className="block text-muted-foreground">{note}</span> : null}
            {line.self_reported ? <span className="block text-muted-foreground">{selfReportedNote(line)}</span> : null}
            {line.reason ? <span className="block text-muted-foreground">{line.reason}</span> : null}
            <span role="status" className="block text-muted-foreground">{done ? "Acknowledged. The warning stays hidden until the code in scope changes again." : ""}</span>
            {canAcknowledge(line) ? (
                open ? (
                    <form className="mt-1 flex flex-col gap-1" onSubmit={(e) => void acknowledge(e)} onKeyDown={(e) => e.key === "Escape" && close(true)}>
                        <label className="text-muted-foreground">
                            Why is this still fine?
                            <input
                                ref={inputRef}
                                className="mt-0.5 w-full rounded-[10px] border border-border bg-background px-2 py-1 focus-visible:outline-2 focus-visible:outline-ring"
                                value={reason}
                                onChange={(e) => setReason(e.target.value)}
                                maxLength={500}
                                required
                            />
                        </label>
                        <span className="flex gap-2">
                            <button type="submit" className={sheetButtonClass} disabled={busy || !reason.trim()}>
                                Acknowledge
                            </button>
                            <button type="button" className={sheetButtonClass} disabled={busy} onClick={() => close(true)}>
                                Cancel
                            </button>
                        </span>
                        {err ? <span role="alert" className="text-destructive">{err}</span> : null}
                    </form>
                ) : (
                    <button ref={openRef} type="button" aria-label={`Acknowledge stale ${lineTitle(line)}`} className={`${sheetButtonClass} mt-1`} onClick={() => setOpen(true)}>
                        Acknowledge
                    </button>
                )
            ) : null}
        </li>
    );
}

// One report an agent handed back: its markdown body (as text, not rendered HTML) and, until it
// is promoted, a path field prefilled from the node's first deliverable.
function ReportRow({ nodeId, report, promotedTo, deliverables, onPromoted }: { nodeId: string; report: LedgerRecord; promotedTo?: string; deliverables: string[]; onPromoted: () => void }) {
    const [path, setPath] = useState(deliverables[0] ?? "");
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState("");
    async function promote(e: FormEvent, overwrite = false) {
        e.preventDefault();
        if (!path.trim()) return;
        setBusy(true);
        setErr("");
        try {
            await promoteReport(report.id, path.trim(), overwrite);
            onPromoted();
        } catch (e) {
            setErr(e instanceof Error ? e.message : "could not promote");
        } finally {
            setBusy(false);
        }
    }
    return (
        <li className="text-xs" data-node={nodeId}>
            <details>
                <summary className="cursor-pointer break-words">
                    <span className="font-medium">{report.title}</span>
                    <span className="text-muted-foreground"> · {actorLabel(report) || "unknown"} · {promotedTo ? `promoted to ${promotedTo}` : "not promoted"}</span>
                </summary>
                <pre className="mt-1 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-[10px] border border-border bg-card p-2">{report.text}</pre>
            </details>
            {promotedTo ? null : (
                <form className="mt-1 flex flex-col gap-1" onSubmit={(e) => void promote(e)}>
                    <label className="text-muted-foreground">
                        Write it to
                        <input list={`deliv-${report.id}`} className="mt-0.5 w-full rounded-[10px] border border-border bg-background px-2 py-1" value={path} onChange={(e) => setPath(e.target.value)} required />
                    </label>
                    <datalist id={`deliv-${report.id}`}>
                        {deliverables.map((d) => (
                            <option key={d} value={d} />
                        ))}
                    </datalist>
                    <span className="flex gap-2">
                        <button type="submit" className={sheetButtonClass} disabled={busy || !path.trim()}>Promote</button>
                        {err.includes("already exists") ? (
                            <button type="button" className={sheetButtonClass} disabled={busy} onClick={(e) => void promote(e, true)}>Overwrite</button>
                        ) : null}
                    </span>
                    {err ? <span role="alert" className="text-destructive">{err}</span> : null}
                </form>
            )}
        </li>
    );
}

// One change request another node filed against this node, with the actions its state allows.
// Accepting and declining are the architect's or a human's; this panel is the human's.
function RequestRow({ req, onChanged }: { req: RequestView; onChanged: () => void }) {
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState("");
    const [declining, setDeclining] = useState(false);
    const [reason, setReason] = useState("");
    async function act(status: "accepted" | "declined" | "done", why?: string) {
        setBusy(true);
        setErr("");
        try {
            await postLedger({ kind: "request_status", ref: req.id, status, reason: why, by: "ui" });
            setDeclining(false);
            setReason("");
            onChanged();
        } catch (e) {
            setErr(e instanceof Error ? e.message : "could not update the request");
        } finally {
            setBusy(false);
        }
    }
    const closed = requestIsClosed(req);
    return (
        <li className="break-words text-xs">
            <span className="font-medium">From {req.from}</span> <span className="text-muted-foreground">[{req.status}{req.blocks_source ? ", they are waiting" : ""}]</span>: {req.text}
            {req.paths && req.paths.length > 0 ? <span className="block text-muted-foreground">{req.paths.join(", ")}</span> : null}
            {req.reason ? <span className="block text-muted-foreground">{req.reason}</span> : null}
            {closed ? null : (
                <span className="mt-1 flex flex-wrap gap-2">
                    {req.status === "open" ? (
                        <button type="button" className={sheetButtonClass} disabled={busy} onClick={() => void act("accepted")}>Accept</button>
                    ) : null}
                    <button type="button" className={sheetButtonClass} disabled={busy} onClick={() => void act("done")}>Mark done</button>
                    <button type="button" className={sheetButtonClass} disabled={busy} onClick={() => setDeclining((d) => !d)}>Decline</button>
                </span>
            )}
            {declining ? (
                <form className="mt-1 flex flex-col gap-1" onSubmit={(e) => { e.preventDefault(); if (reason.trim()) void act("declined", reason.trim()); }}>
                    <label className="text-muted-foreground">
                        Why decline?
                        <input className="mt-0.5 w-full rounded-[10px] border border-border bg-background px-2 py-1" value={reason} onChange={(e) => setReason(e.target.value)} required maxLength={500} />
                    </label>
                    <button type="submit" className={sheetButtonClass} disabled={busy || !reason.trim()}>Decline request</button>
                </form>
            ) : null}
            {err ? <span role="alert" className="block text-destructive">{err}</span> : null}
        </li>
    );
}

// What the ledger says about a node: review, verify state per command, open findings and decisions,
// then the record timeline. Read-only; acting on items happens in the Inbox.
export function NodeEvidence({
    summary,
    records,
    error,
    readiness,
    readinessError,
    onChanged,
    deliverables = [],
}: {
    summary?: LedgerSummary;
    records: LedgerRecord[];
    error?: string;
    readiness?: Readiness | null;
    readinessError?: string;
    onChanged?: () => void;
    /** The node's declared deliverable paths, offered when promoting a report. */
    deliverables?: string[];
}) {
    if (error) return <p role="alert" className="text-xs text-destructive">{error}</p>;
    if (!summary) return <p className="text-xs text-muted-foreground">Loading evidence</p>;
    const verifyClass = summary.verify_state === "pass" ? "" : summary.verify_state === "fail" ? "text-destructive" : "text-muted-foreground italic";
    return (
        <div className="flex flex-col gap-3 text-sm">
            {readiness ? null : <p className={`text-xs ${verifyClass}`}>{VERIFY_LABEL[summary.verify_state]}</p>}
            {readinessError ? <p role="alert" className="text-xs text-destructive">{readinessError}</p> : null}
            {readiness && readiness.done_blockers.length > 0 ? (
                <div role="status" className="text-xs">
                    <p className="font-medium">Done would be refused:</p>
                    <ul className="list-disc pl-4 text-muted-foreground">
                        {readiness.done_blockers.map((b) => (
                            <li key={b} className="break-words">{b}</li>
                        ))}
                    </ul>
                </div>
            ) : null}
            {summary.text_stale && summary.text_stale.length > 0 ? (
                <p role="status" className="text-xs font-medium text-destructive">
                    This node&apos;s text disagrees with the design (ledger {summary.text_stale.join(", ")}). Update its spec or contract.
                </p>
            ) : null}
            <p className="text-xs text-muted-foreground">
                {summary.latest_review ? `Latest review: ${summary.latest_review.verdict} by ${summary.latest_review.by ?? "unknown"}` : "No review recorded"}
                {summary.overrides ? ` · overridden ${summary.overrides} time${summary.overrides === 1 ? "" : "s"}` : ""}
            </p>
            {summary.open_findings.map((f) => (
                <p key={f.id} className="break-words text-xs">
                    <span className="font-medium">[{f.severity}]</span> {f.text} {f.location ? <span className="text-muted-foreground">({f.location})</span> : null}
                </p>
            ))}
            {summary.open_decisions.map((d) => (
                <p key={d.id} className="break-words text-xs">
                    <span className="font-medium">[decision]</span> {d.question}
                </p>
            ))}
            {readiness ? (
                <>
                    <ul aria-label="Observed evidence" className="flex flex-col gap-1.5">
                        {observedLines(readiness).map((l) => (
                            <ReadinessRow key={`${l.kind}:${l.name ?? ""}`} line={l} onAcknowledged={() => onChanged?.()} />
                        ))}
                    </ul>
                    {readiness.warnings.length > 0 ? (
                        <ul className="text-xs text-muted-foreground">
                            {readiness.warnings.map((w) => (
                                <li key={w} className="break-words">{w}</li>
                            ))}
                        </ul>
                    ) : null}
                    <p className="text-xs text-muted-foreground">
                        Finish status for an agent: {readiness.may_set.finish_status || "none (report to the architect)"}. This lists evidence; it does not approve the node.
                    </p>
                </>
            ) : null}
            {requestsOf(records).length > 0 ? (
                <ul aria-label="Change requests" className="flex flex-col gap-2">
                    {requestsOf(records).map((v) => (
                        <RequestRow key={v.id} req={v} onChanged={() => onChanged?.()} />
                    ))}
                </ul>
            ) : null}
            {reportsOf(records).length > 0 ? (
                <ul aria-label="Reports" className="flex flex-col gap-2">
                    {reportsOf(records).map((v) => (
                        <ReportRow key={v.record.id} nodeId={summary.node_id} report={v.record} promotedTo={v.promotedTo} deliverables={deliverables} onPromoted={() => onChanged?.()} />
                    ))}
                </ul>
            ) : null}
            {records.length > 0 ? (
                <details className="text-xs">
                    <summary className="cursor-pointer text-muted-foreground">{records.length} record{records.length === 1 ? "" : "s"}</summary>
                    <ol className="mt-1 flex flex-col gap-0.5">
                        {[...records].reverse().map((r) => (
                            <li key={r.id} className="break-words text-muted-foreground">
                                {r.at.slice(0, 16)} {r.kind}
                                {r.severity ? ` ${r.severity}` : ""}
                                {r.verdict ? ` ${r.verdict}` : ""}
                                {r.result ? ` ${r.result}` : ""}
                                {r.status ? ` ${r.status}` : ""}
                                {actorLabel(r) ? ` (${actorLabel(r)})` : ""}
                                {r.origin ? ` [${r.origin}]` : ""}
                            </li>
                        ))}
                    </ol>
                </details>
            ) : null}
        </div>
    );
}

export { evidenceSummary };
