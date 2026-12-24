import { useEffect, useState, useSyncExternalStore } from "react";
import { Link } from "react-router";
import { partSelection } from "../part-selection";
import { trimCrumbsToPart } from "../parts-scope";
import { nodeAncestorChain } from "../relationship-breadcrumb";

// Shown while a part is selected and the node on screen is outside it (reached by a link, search
// or a typed address). Navigation still works; this only says where you are and how to get back.
export function PartBanner({ nodeId, refreshKey }: { nodeId?: string; refreshKey: number }) {
    const part = useSyncExternalStore(partSelection.subscribe, () => partSelection.get().part, () => null);
    const [outside, setOutside] = useState<{ id: string; outside: boolean } | null>(null);

    useEffect(() => {
        if (!part || !nodeId) return;
        const ac = new AbortController();
        nodeAncestorChain(nodeId, ac.signal, true)
            .then((chain) => {
                if (!ac.signal.aborted) setOutside({ id: nodeId, outside: !trimCrumbsToPart(chain, part).inPart });
            })
            .catch(() => undefined);
        return () => ac.abort();
    }, [nodeId, part, refreshKey]);

    if (!part || !nodeId || outside?.id !== nodeId || !outside.outside) return null;
    return (
        <div role="status" className="pointer-events-auto flex flex-wrap items-center gap-x-3 gap-y-1 rounded-[12px] border border-border bg-card px-3 py-1.5 text-xs text-foreground">
            <span>
                This is outside the <strong className="font-medium">{part.name}</strong> part.
            </span>
            <Link to="/" className="rounded-full border border-border px-2.5 py-0.5 font-medium hover:bg-accent">
                Back to part
            </Link>
            <button type="button" className="rounded-full border border-border px-2.5 py-0.5 font-medium hover:bg-accent" onClick={() => partSelection.select(null)}>
                Show all
            </button>
        </div>
    );
}
