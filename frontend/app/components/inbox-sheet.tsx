import { useCallback, useEffect, useId, useRef, useState, type ButtonHTMLAttributes, type RefObject } from "react";
import { acceptAll, getFindings, getInbox, postLedger, promoteReport, putGate, rejectAll, updateNode, type AgentClosedFinding, type InboxRow, type LedgerFinding } from "../api";
import { BadgeCheckIcon, BanIcon, CheckIcon, CircleCheckIcon, ListChecksIcon, SendIcon, Undo2Icon, UserRoundIcon, XIcon, CircleHelpIcon, EyeIcon, FileWarningIcon, GitPullRequestIcon, FileTextIcon, HandHelpingIcon, KeyRoundIcon, MessageCircleQuestionIcon, TriangleAlertIcon, type LucideIcon } from "lucide-react";
import { ageText, agentPrompt, agentRows, blockingText, humanRows, isGateRefusal, labelWithId, parseRefusal, readyToMarkDone } from "../inbox";
import { AcceptedNotice } from "./accepted-notice";
import { Notice } from "./notice";
import { RefreshButton } from "./refresh-button";
import { Sheet, sheetCardClass } from "./sheet";
import { sheetButtonClass } from "./method-sheet";

// Outline action with a visible text label; the long aria-label names the item acted on.
function ActionButton({ icon: Icon, label, tooltip, tone = "plain", ...rest }: { icon: LucideIcon; label: string; tooltip: string; tone?: "plain" | "primary" | "danger" | "success" } & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "children" | "aria-label">) {
    return (
        <button
            type="button"
            aria-label={label}
            {...rest}
            className={`inline-flex min-h-8 shrink-0 items-center gap-1.5 rounded-full border px-3 text-xs font-medium hover:bg-accent focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50 ${
                tone === "danger" ? "border-destructive/40 text-destructive" : tone === "success" ? "border-emerald-600/40 text-emerald-700 dark:text-emerald-400" : tone === "primary" ? "border-foreground/40 text-foreground" : "border-border text-foreground"
            }`}
        >
            <Icon className="size-3.5" aria-hidden />
            {tooltip}
        </button>
    );
}

const inputClass = "min-w-0 flex-1 rounded-[10px] border border-border bg-background px-2 py-1 text-sm focus-visible:outline-2 focus-visible:outline-ring";

const KIND_ICON: Record<InboxRow["kind"], LucideIcon> = {
    finding: TriangleAlertIcon,
    decision: CircleHelpIcon,
    review: EyeIcon,
    sync: FileWarningIcon,
    gate: KeyRoundIcon,
    owner: MessageCircleQuestionIcon,
    proposal: GitPullRequestIcon,
    report: FileTextIcon,
    request: HandHelpingIcon,
};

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
    const [agentClosed, setAgentClosed] = useState<AgentClosedFinding[]>([]);
    const [copied, setCopied] = useState("");
    const closeRef = useRef<HTMLButtonElement>(null);
    const [all, setAll] = useState<InboxRow[]>([]);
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
        return Promise.all([getInbox({}, signal), getFindings(signal)])
            .then(([inbox, f]) => {
                if (signal.aborted) return;
                setAll(inbox.rows);
                setAgentClosed(f.agent_closed ?? []);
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

    const rows = humanRows(all);
    const ready = readyToMarkDone(rows);
    const withAgent = agentRows(all);

    async function copyPrompt(f: LedgerFinding) {
        try {
            await navigator.clipboard.writeText(agentPrompt(f));
            setCopied(f.id);
        } catch {
            setRowError((e) => ({ ...e, [f.id]: `Could not copy. The prompt is: ${agentPrompt(f)}` }));
        }
    }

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
        void act(row.key, () => updateNode(row.node_id ?? "", { status: "done", ...(override ? { override } : {}) }));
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
        const nodeId = row.node_id ?? "";
        const label = labelWithId(row.node_name, nodeId);
        const blocking = blockingText(row.blocks_count);
        const finding = row.finding;
        const decision = row.decision;
        const blockers = row.blockers ?? [];
        const draft = drafts[row.key] ?? "";
        const setDraft = (v: string) => setDrafts((d) => ({ ...d, [row.key]: v }));
        const err = rowError[row.key];
        const busy = pending.has(row.key);
        const headingId = `${titleId}-${row.key}`;
        const refusal = err ? parseRefusal(err) : null;
        const KindIcon = KIND_ICON[row.kind];
        return (
            <li key={row.key} aria-labelledby={headingId} className={`${sheetCardClass} relative p-3 pr-10 text-sm`}>
                <KindIcon aria-hidden className="absolute top-3 right-3 size-4 text-muted-foreground" />
                {blocking ? <p className="mb-1 text-xs font-semibold">{blocking.charAt(0).toUpperCase() + blocking.slice(1)}</p> : null}
                <p id={headingId} className="break-words font-medium">
                    {row.kind === "finding" ? `Finding [${row.severity}] on ${label}` : null}
                    {row.kind === "owner" ? `An agent needs you: finding [${row.severity}] on ${label}` : null}
                    {row.kind === "decision" ? `Decision for ${label}` : null}
                    {row.kind === "review" ? `Needs review: ${label}` : null}
                    {row.kind === "gate" ? `Gate (${row.gate?.kind}) on ${label}` : null}
                    {row.kind === "sync" ? `Text out of date: ${label}` : null}
                    {row.kind === "proposal" ? row.text : null}
                    {row.kind === "request" ? `Change request: ${row.request?.from} asks ${label}` : null}
                    {row.kind === "report" ? `Report from ${row.report?.by || "an agent"} on ${label}` : null}
                </p>
                {row.kind === "request" && row.request ? (
                    <>
                        <p className="mt-1 break-words text-muted-foreground">{row.request.text}</p>
                        {row.request.paths && row.request.paths.length > 0 ? <p className="text-xs text-muted-foreground">{row.request.paths.join(", ")}</p> : null}
                        {row.request.blocks_source ? <p className="text-xs text-muted-foreground">{row.request.from} is waiting on this.</p> : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <ActionButton icon={CheckIcon} tone="success" tooltip="Accept" label={`Accept change request from ${row.request.from}`} disabled={busy} onClick={() => void act(row.key, () => postLedger({ kind: "request_status", ref: row.key, status: "accepted", by: "ui" }))} />
                            <input aria-label={`Reason for declining the request from ${row.request.from}`} className={inputClass} value={draft} placeholder="Reason to decline" onChange={(e) => setDraft(e.target.value)} />
                            <ActionButton icon={XIcon} tone="danger" tooltip="Decline" label={`Decline change request from ${row.request.from}`} disabled={busy || !draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "request_status", ref: row.key, status: "declined", reason: draft.trim(), by: "ui" }))} />
                        </div>
                    </>
                ) : null}
                {row.kind === "report" && row.report ? (
                    <>
                        <p className="mt-1 break-words text-muted-foreground">{row.report.title}</p>
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            {row.report.deliverables.map((d) => (
                                <button key={d} type="button" className={sheetButtonClass} disabled={busy} aria-label={`Promote ${row.report?.title} to ${d}`} onClick={() => void act(row.key, () => promoteReport(row.key, d))}>
                                    Promote to {d}
                                </button>
                            ))}
                            {row.report.deliverables.length === 0 ? <span className="text-xs text-muted-foreground">This node declares no deliverable path to promote to.</span> : null}
                        </div>
                    </>
                ) : null}
                {(row.kind === "finding" || row.kind === "owner") && finding ? (
                    <>
                        <p className="mt-1 break-words text-muted-foreground">{finding.text}</p>
                        {finding.location ? <p className="text-xs text-muted-foreground">{finding.location}</p> : null}
                        {row.kind === "owner" ? (
                            <p className="mt-1 break-words text-sm">
                                <span className="font-medium">The agent says:</span> {row.reason || "(no reason given)"}
                            </p>
                        ) : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <ActionButton icon={CheckIcon} tone="success" tooltip="Mark resolved" label={`Mark finding resolved on ${label}`} disabled={busy} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: finding.id, status: "resolved", by: "ui" }))} />
                            <ActionButton icon={UserRoundIcon} tooltip={row.kind === "owner" ? "Hand back to agent" : "Ask agent to resolve"} label={`${row.kind === "owner" ? "Hand back to agent" : "Ask agent to resolve"} finding on ${label}`} disabled={busy} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: finding.id, status: "open", assignee: "agent", by: "ui" }))} />
                            <input aria-label={`Reason to waive finding on ${label}`} className={inputClass} placeholder="Reason to waive" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            <ActionButton icon={BanIcon} tone="plain" tooltip="Waive" label={`Waive finding on ${label}`} disabled={busy || !draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "finding_status", ref: finding.id, status: "waived", reason: draft.trim(), by: "ui" }))} />
                        </div>
                    </>
                ) : null}
                {row.kind === "decision" && decision ? (
                    <>
                        <p className="mt-1 break-words text-muted-foreground">{decision.question}</p>
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <input aria-label={`Answer for ${label}`} className={inputClass} placeholder="Your answer" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            <ActionButton icon={SendIcon} tone="primary" tooltip="Answer" label={`Answer decision for ${label}`} disabled={busy || !draft.trim()} onClick={() => void act(row.key, () => postLedger({ kind: "decision_answer", ref: decision.id, answer: draft.trim(), by: "ui" }))} />
                        </div>
                    </>
                ) : null}
                {row.kind === "sync" ? (
                    <p className="mt-1 break-words text-muted-foreground">
                        A recorded finding or decision (ledger {(row.record_ids ?? []).join(", ")}) says this node&apos;s spec or contract must change. It clears when the text is edited. Agents are warned not to trust it until then.
                    </p>
                ) : null}
                {row.kind === "gate" && row.gate ? (
                    <>
                        {row.gate.note ? <p className="mt-1 break-words text-muted-foreground">{row.gate.note}</p> : null}
                        <div className="mt-2">
                            <ActionButton icon={CheckIcon} tone="primary" tooltip="Mark done" label={`Mark ${row.gate.kind} gate done on ${label}`} disabled={busy} onClick={() => void act(row.key, () => putGate(nodeId, row.gate?.index ?? 0, true))} />
                        </div>
                    </>
                ) : null}
                {row.kind === "review" ? (
                    <>
                        {blockers.length > 0 && !refusal ? (
                            <Notice tone="warning" title="Done is blocked">
                                <ul className="list-disc pl-4">
                                    {blockers.map((b) => (
                                        <li key={b}>{b}</li>
                                    ))}
                                </ul>
                            </Notice>
                        ) : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            {blockers.some((b) => b.startsWith("review is required")) ? (
                                <ActionButton icon={BadgeCheckIcon} tone="success" tooltip="Approve"
                                   
                                    label={`Approve ${label}`}
                                    disabled={busy}
                                   
                                    onClick={() => void act(row.key, () => postLedger({ kind: "review", node_id: nodeId, verdict: "approve", by: "ui", actor: "human", role: "human" }))}
                                 />
                            ) : null}
                            {refused.has(row.key) ? (
                                <input aria-label={`Override reason for ${label}`} className={inputClass} placeholder="Reason to override the gate (recorded)" value={draft} onChange={(e) => setDraft(e.target.value)} />
                            ) : null}
                            <ActionButton
                                icon={CircleCheckIcon}
                                tone="primary"
                                tooltip={refused.has(row.key) ? "Mark done with override" : "Mark done"}
                                label={`Mark ${label} done${refused.has(row.key) ? " with override" : ""}`}
                                disabled={busy || (refused.has(row.key) && !draft.trim())}
                                onClick={() => markDone(row)}
                            />
                        </div>
                    </>
                ) : null}
                {row.kind === "proposal" && row.proposal ? (
                    <>
                        <p className="mt-1 flex flex-wrap items-center gap-x-2 text-xs text-muted-foreground">
                            <code className="font-mono text-[11px]">{row.key}</code>
                            <span>{row.proposal.source}</span>
                            {row.at ? <time dateTime={row.at} title={row.at}>{ageText(row.at)}</time> : null}
                        </p>
                        {(row.node_ids ?? []).length > 0 ? <p className="mt-1 break-words text-xs text-muted-foreground">{(row.node_ids ?? []).join(", ")}</p> : null}
                        <div className="mt-2 flex flex-wrap items-center gap-2">
                            <ActionButton icon={ListChecksIcon} tooltip="Accept all" label={`Accept proposal ${row.key}`} disabled={busy} onClick={() =>
                                    void act(row.key, async () => {
                                        const res = await acceptAll(row.key);
                                        const bad = [...res.failed.map((f) => `${f.op} ${f.node_id}: ${f.error}`), ...res.skipped.map((s) => `skipped: ${s.reason ?? "not applied"}`)];
                                        if (bad.length > 0) throw new Error(`Not accepted: ${bad.join("; ")}`);
                                    })
                                } />
                            <ActionButton icon={XIcon} tone="danger" tooltip="Reject" label={`Reject proposal ${row.key}`} disabled={busy} onClick={() => void act(row.key, () => rejectAll(row.key))} />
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
        <Sheet
            title="Inbox"
            meta={loading || error ? null : `${rows.length} waiting`}
            actions={<RefreshButton label="Refresh inbox" onClick={() => setReload((n) => n + 1)} />}
            closeLabel="Close inbox"
            closeRef={closeRef}
            onClose={onClose}
            returnFocusRef={returnFocusRef}
        >
                <p className="text-sm text-muted-foreground">Waiting on you, most blocking first. Done is refused while a blocker, open decision, missing review or missing verify evidence stands; override with a recorded reason.</p>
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
                {withAgent.length > 0 ? (
                    <section aria-labelledby={`${titleId}-agent`} className="mt-6 border-t border-border pt-4 text-sm">
                        <h3 id={`${titleId}-agent`} className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                            With an agent ({withAgent.length})
                        </h3>
                        <p className="mt-1 text-xs text-muted-foreground">ambit cannot message an agent. It sees the request when it next reads the node; copy the prompt to ask it now.</p>
                        <ul className="mt-2 flex flex-col gap-3">
                            {withAgent.map((r) => {
                                const f = r.finding as LedgerFinding;
                                const label = labelWithId(r.node_name, r.node_id);
                                return (
                                    <li key={f.id} className={`${sheetCardClass} p-3`}>
                                        <p className="font-medium">
                                            Waiting for an agent: finding [{f.severity}] on {label}
                                        </p>
                                        <p className="mt-1 break-words text-muted-foreground">{f.text}</p>
                                        <div className="mt-2 flex flex-wrap gap-2">
                                            <button type="button" className={sheetButtonClass} aria-label={`Copy prompt for finding on ${label}`} onClick={() => void copyPrompt(f)}>
                                                {copied === f.id ? "Prompt copied" : "Copy prompt"}
                                            </button>
                                            <ActionButton icon={Undo2Icon} tone="plain" tooltip="Take back" disabled={pending.has(f.id)} label={`Take back finding on ${label}`} onClick={() => void act(f.id, () => postLedger({ kind: "finding_status", ref: f.id, status: "open", by: "ui" }))} />
                                            <ActionButton icon={CheckIcon} tone="success" tooltip="Mark resolved" disabled={pending.has(f.id)} label={`Mark finding resolved on ${label}`} onClick={() => void act(f.id, () => postLedger({ kind: "finding_status", ref: f.id, status: "resolved", by: "ui" }))} />
                                        </div>
                                        {rowError[f.id] ? (
                                            <Notice tone="error" title="That did not work" role="alert">
                                                {rowError[f.id]}
                                            </Notice>
                                        ) : null}
                                    </li>
                                );
                            })}
                        </ul>
                    </section>
                ) : null}
                <AcceptedNotice version={version + reload} agentClosed={agentClosed} />
        </Sheet>
    );
}
