import { useEffect, useState } from "react";
import { getLedger, type LedgerRecord, type LedgerSummary } from "../api";
import { VERIFY_LABEL, evidenceSummary } from "../evidence";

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

// What the ledger says about a node: review, verify state per command, open findings and decisions,
// then the record timeline. Read-only; acting on items happens in the Inbox.
export function NodeEvidence({ summary, records, error }: { summary?: LedgerSummary; records: LedgerRecord[]; error?: string }) {
    if (error) return <p role="alert" className="text-xs text-destructive">{error}</p>;
    if (!summary) return <p className="text-xs text-muted-foreground">Loading evidence</p>;
    const verifyClass = summary.verify_state === "pass" ? "" : summary.verify_state === "fail" ? "text-destructive" : "text-muted-foreground italic";
    return (
        <div className="flex flex-col gap-3 text-sm">
            <p className={`text-xs ${verifyClass}`}>{VERIFY_LABEL[summary.verify_state]}</p>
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
            {summary.latest_verify.length > 0 ? (
                <ul className="text-xs text-muted-foreground">
                    {summary.latest_verify.map((v) => (
                        <li key={v.command} className="break-words">
                            <code>{v.command}</code>: {v.result}
                        </li>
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
                                {r.by ? ` (${r.by})` : ""}
                            </li>
                        ))}
                    </ol>
                </details>
            ) : null}
        </div>
    );
}

export { evidenceSummary };
