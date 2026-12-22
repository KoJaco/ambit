import { useEffect, useId, useRef, useState } from "react";
import { getProposalAuditDigest, type AgentClosedFinding, type AuditEntry } from "../api";
import { AGENT_CLOSED_SEEN_KEY, SEEN_KEY, addMarker, digestSummary, entryMarker, entryViews, parseMarkers, ruleLabel, splitSeen, totals } from "../audit-digest";
import { Notice } from "./notice";
import { sheetButtonClass } from "./method-sheet";

// Storage can be blocked; the notification then simply comes back next time.
function readMarkers(key = SEEN_KEY): string[] {
    try {
        return parseMarkers(window.localStorage.getItem(key));
    } catch {
        return [];
    }
}

function EntryList({ entries }: { entries: AuditEntry[] }) {
    return (
        <ul className="mt-2 flex flex-col gap-2">
            {entryViews(entries).map((e) => (
                <li key={e.key} className="border-t border-border pt-2">
                    <p className="flex flex-wrap items-baseline gap-x-2">
                        <span className="font-mono text-xs font-medium">{e.shortId}</span>
                        <time className="text-xs text-muted-foreground" title={e.timestamp}>
                            {e.age}
                        </time>
                    </p>
                    <ul className="mt-1 flex flex-col gap-1">
                        {e.ops.map((o) => (
                            <li key={o.key} className="text-xs break-words">
                                {o.text} <span className="font-mono text-muted-foreground">({ruleLabel(o.rule)})</span>
                            </li>
                        ))}
                    </ul>
                </li>
            ))}
        </ul>
    );
}

// Proposals the architect agent accepted on its own. Information, not work: it sits under the
// action rows, is never counted as waiting, and is cleared by marking it seen.
export function AcceptedNotice({ version, agentClosed }: { version: number; agentClosed: AgentClosedFinding[] }) {
    const headingId = useId();
    const headingRef = useRef<HTMLHeadingElement>(null);
    const [entries, setEntries] = useState<AuditEntry[]>([]);
    const [markers, setMarkers] = useState<string[]>(() => readMarkers());
    const [open, setOpen] = useState(false);
    const [earlier, setEarlier] = useState(false);
    const [error, setError] = useState("");
    const [closedSeen, setClosedSeen] = useState<string[]>(() => readMarkers(AGENT_CLOSED_SEEN_KEY));
    const newClosed = agentClosed.filter((c) => !closedSeen.includes(c.closing.id));

    function markClosedSeen() {
        const next = newClosed.reduce((m, c) => addMarker(m, c.closing.id), closedSeen);
        setClosedSeen(next);
        try {
            window.localStorage.setItem(AGENT_CLOSED_SEEN_KEY, JSON.stringify(next));
        } catch {
            // Kept for this visit only.
        }
        headingRef.current?.focus();
    }

    useEffect(() => {
        const ac = new AbortController();
        getProposalAuditDigest({}, ac.signal)
            .then((d) => {
                setEntries(d.entries ?? []);
                setError("");
            })
            .catch((err) => {
                if (!ac.signal.aborted) setError(err instanceof Error ? err.message : "request failed");
            });
        return () => ac.abort();
    }, [version]);

    const { seen, unseen } = splitSeen(entries, markers);
    if (!error && entries.length === 0 && newClosed.length === 0) return null;

    function markSeen() {
        const next = addMarker(markers, entryMarker(unseen[unseen.length - 1]));
        setMarkers(next);
        setOpen(false);
        try {
            window.localStorage.setItem(SEEN_KEY, JSON.stringify(next));
        } catch {
            // Kept for this visit only.
        }
        // The button goes away with the row.
        headingRef.current?.focus();
    }

    return (
        <section aria-labelledby={headingId} className="mt-6 border-t border-border pt-4 text-sm">
            <h3 ref={headingRef} tabIndex={-1} id={headingId} className="text-xs font-semibold uppercase tracking-wide text-muted-foreground outline-none">
                For your information
            </h3>
            {newClosed.length > 0 ? (
                <div className="mt-2 rounded-[14px] border border-border bg-card p-3 shadow">
                    <p className="font-medium">
                        {newClosed.length === 1 ? "An agent closed 1 finding you sent it." : `Agents closed ${newClosed.length} findings you sent them.`}
                    </p>
                    <ul className="mt-2 flex flex-col gap-2">
                        {newClosed.map((c) => (
                            <li key={c.closing.id} className="border-t border-border pt-2 text-xs break-words">
                                <p>
                                    <span className="font-mono">{c.finding.node_id}</span>: {c.finding.text}
                                </p>
                                <p className="text-muted-foreground">
                                    {c.closing.status === "waived" ? "Waived" : "Resolved"}: {c.closing.reason}
                                </p>
                            </li>
                        ))}
                    </ul>
                    <button type="button" className={`${sheetButtonClass} mt-2`} onClick={markClosedSeen}>
                        Mark as seen
                    </button>
                </div>
            ) : null}
            {error ? (
                <Notice tone="warning" title="Could not load auto-accepted proposals">
                    {error}
                </Notice>
            ) : null}
            {unseen.length > 0 ? (
                <div className="mt-2 rounded-[14px] border border-border bg-card p-3 shadow">
                    <p className="font-medium">{digestSummary(totals(unseen))}</p>
                    <div className="mt-2 flex flex-wrap gap-2">
                        <button type="button" aria-expanded={open} className={sheetButtonClass} onClick={() => setOpen((v) => !v)}>
                            {open ? "Hide changes" : "Show changes"}
                        </button>
                        <button type="button" className={sheetButtonClass} onClick={markSeen}>
                            Mark as seen
                        </button>
                    </div>
                    {open ? <EntryList entries={unseen} /> : null}
                </div>
            ) : error || entries.length === 0 ? null : (
                <p className="mt-2 text-muted-foreground">No new auto-accepted proposals.</p>
            )}
            {seen.length > 0 ? (
                <>
                    <button type="button" aria-expanded={earlier} className={`${sheetButtonClass} mt-2`} onClick={() => setEarlier((v) => !v)}>
                        {earlier ? "Hide earlier" : "Show earlier"}
                    </button>
                    {earlier ? <EntryList entries={seen} /> : null}
                </>
            ) : null}
        </section>
    );
}
