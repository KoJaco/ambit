import { useEffect, useState } from "react";
import { getInbox } from "../api";

// How many Inbox rows are waiting on a person, for the control-bar badge. Refetches when
// `version` changes. A failed fetch keeps the last count.
export function useInboxCount(version: number): number {
    const [count, setCount] = useState(0);
    useEffect(() => {
        const ac = new AbortController();
        getInbox({ assignee: "human" }, ac.signal)
            .then((r) => {
                if (!ac.signal.aborted) setCount(r.rows.length);
            })
            .catch(() => {});
        return () => ac.abort();
    }, [version]);
    return count;
}
