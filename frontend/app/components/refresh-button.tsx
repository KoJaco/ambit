import { RefreshCwIcon } from "lucide-react";
import { Tooltip } from "./tooltip";

// Icon-only refresh for a sheet header, beside the close button.
export function RefreshButton({ label, onClick }: { label: string; onClick: () => void }) {
    return (
        <Tooltip label={label}>
            <button
                type="button"
                aria-label={label}
                onClick={onClick}
                className="inline-flex size-8 items-center justify-center rounded-full text-foreground hover:bg-accent hover:ring-1 hover:ring-inset hover:ring-border focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
            >
                <RefreshCwIcon className="size-4" aria-hidden />
            </button>
        </Tooltip>
    );
}
