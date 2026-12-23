import { useEffect, useId, useMemo, useRef, useState, type RefObject } from "react";
import { useNavigate } from "react-router";
import { getLevel, getNode } from "../api";
import { collectNodes } from "../node-contract";
import { containingLevelHref } from "../method-ui";
import { searchNodes } from "../node-search";
import { Notice } from "./notice";
import { Sheet, sheetCardClass } from "./sheet";

const inputClass = "w-full rounded-[10px] border border-border bg-background px-3 py-2 text-sm focus-visible:outline-2 focus-visible:outline-ring";

// Find a node by name or id, then open the level that holds it with the node selected.
export function NodeSearchSheet({ onClose, returnFocusRef }: { onClose: () => void; returnFocusRef?: RefObject<HTMLElement | null> }) {
    const navigate = useNavigate();
    const inputId = useId();
    const listId = useId();
    const closeRef = useRef<HTMLButtonElement>(null);
    const inputRef = useRef<HTMLInputElement>(null);
    const [nodes, setNodes] = useState<{ id: string; name: string }[] | null>(null);
    const [query, setQuery] = useState("");
    const [error, setError] = useState("");
    const hits = useMemo(() => searchNodes(nodes ?? [], query), [nodes, query]);

    useEffect(() => {
        const ac = new AbortController();
        collectNodes((parent) => getLevel(parent, ac.signal).then((l) => l.children), 2000)
            .then((list) => {
                if (!ac.signal.aborted) setNodes(list);
            })
            .catch((err) => {
                if (!ac.signal.aborted) setError(err instanceof Error ? err.message : "could not load the nodes");
            });
        return () => ac.abort();
    }, []);

    async function open(id: string) {
        setError("");
        try {
            const node = await getNode(id);
            onClose();
            navigate(containingLevelHref(node.parent_id), { state: { select: { kind: "node", id: node.id, name: node.name } } });
        } catch (err) {
            setError(err instanceof Error ? err.message : "could not open that node");
        }
    }

    return (
        <Sheet title="Find a node" initialFocusRef={inputRef} closeLabel="Close node search" closeRef={closeRef} onClose={onClose} returnFocusRef={returnFocusRef}>
            <label htmlFor={inputId} className="text-sm text-muted-foreground">
                Search by name or id
            </label>
            <input
                id={inputId}
                ref={inputRef}
                className={`${inputClass} mt-1`}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                onKeyDown={(e) => {
                    if (e.key === "Enter" && hits[0]) {
                        e.preventDefault();
                        void open(hits[0].id);
                    }
                }}
                aria-describedby={`${listId}-status`}
            />
            <p id={`${listId}-status`} role="status" aria-live="polite" className="mt-2 text-xs text-muted-foreground">
                {nodes === null && !error ? "Loading nodes" : hits.length === 0 ? "No node matches." : `${hits.length >= 50 ? "First 50 nodes" : `${hits.length} node${hits.length === 1 ? "" : "s"}`}. Enter opens the first.`}
            </p>
            {error ? (
                <Notice tone="error" title="That did not work" role="alert">
                    {error}
                </Notice>
            ) : null}
            <ul id={listId} className="mt-2 flex flex-col gap-2">
                {hits.map((h) => (
                    <li key={h.id}>
                        <button type="button" className={`${sheetCardClass} w-full p-3 text-left text-sm hover:bg-card focus-visible:outline-2 focus-visible:outline-ring`} onClick={() => void open(h.id)}>
                            <span className="font-medium">{h.name}</span> <code className="font-mono text-xs text-muted-foreground">{h.id}</code>
                        </button>
                    </li>
                ))}
            </ul>
        </Sheet>
    );
}
