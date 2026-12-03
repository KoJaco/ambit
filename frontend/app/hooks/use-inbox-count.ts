import { useEffect, useState } from "react";
import { getBuildOrder, getFindings } from "../api";
import { buildInbox } from "../inbox";

// How many Inbox rows are waiting on a person, for the control-bar badge. Refetches when
// `version` changes. A failed fetch keeps the last count.
export function useInboxCount(version: number): number {
    const [count, setCount] = useState(0);
    useEffect(() => {
        const ac = new AbortController();
        Promise.all([getBuildOrder(undefined, ac.signal), getFindings(ac.signal)])
            .then(([plan, f]) => {
                if (ac.signal.aborted) return;
                setCount(buildInbox({ plan, findings: f.findings, decisions: f.decisions, doneBlockers: f.done_blockers, textStale: f.text_stale }).length);
            })
            .catch(() => {});
        return () => ac.abort();
    }, [version]);
    return count;
}
