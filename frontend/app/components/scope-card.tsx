import { useEffect, useId, useState } from "react";
import { getParts, putParts, type ModelScope } from "../api";
import { partSelection } from "../part-selection";
import { SCOPE_CHANGED_EVENT } from "../scope-event";
import { sheetCardClass } from "./sheet";

const OPTIONS: { value: ModelScope; label: string; help: string }[] = [
    { value: "whole", label: "Whole repository", help: "The model describes everything. Drift reports any file no node owns." },
    { value: "partial", label: "Parts only", help: "The model describes the parts you define. Drift ignores files outside them." },
];

// Whether the model covers the whole repository or only some parts of it.
export function ScopeCard() {
    const id = useId();
    const [scope, setScope] = useState<ModelScope | null>(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        const ac = new AbortController();
        getParts(ac.signal)
            .then((info) => setScope(info.scope))
            .catch(() => {});
        return () => ac.abort();
    }, []);

    async function choose(next: ModelScope) {
        setBusy(true);
        setError("");
        try {
            const info = await putParts({ scope: next });
            setScope(info.scope);
            if (info.scope === "whole") partSelection.select(null);
            partSelection.sync(info.parts, info.scope === "partial");
            window.dispatchEvent(new Event(SCOPE_CHANGED_EVENT));
        } catch (err) {
            setError(err instanceof Error ? err.message : "could not change the scope");
        } finally {
            setBusy(false);
        }
    }

    // Older servers have no /parts: nothing to choose.
    if (scope === null) return null;
    return (
        <fieldset className={`${sheetCardClass} mt-3 min-w-0 p-3`}>
            <legend className="sr-only">Model scope</legend>
            <p aria-hidden className="mb-2 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                Model scope
            </p>
            <div className="flex flex-col gap-2">
                {OPTIONS.map((o) => (
                    <label key={o.value} className="flex cursor-pointer items-start gap-2 text-sm">
                        <input
                            type="radio"
                            name={`${id}-scope`}
                            className="mt-0.5 size-4 shrink-0 accent-[var(--color-primary)]"
                            checked={scope === o.value}
                            disabled={busy}
                            onChange={() => void choose(o.value)}
                        />
                        <span>
                            <span className="font-medium">{o.label}</span>
                            <span className="block text-xs text-muted-foreground">{o.help}</span>
                        </span>
                    </label>
                ))}
            </div>
            {error ? (
                <p role="alert" className="mt-2 text-sm text-destructive">
                    {error}
                </p>
            ) : null}
        </fieldset>
    );
}
