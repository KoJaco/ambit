import clsx from "clsx";
import { Check, X } from "lucide-react";
import { IconButton } from "./sheet-ui";

export function ReviewOpActions({
    canAccept,
    needsConfirm,
    busy,
    onAccept,
    onReject,
    label,
    className,
}: {
    canAccept: boolean;
    needsConfirm: boolean;
    busy: boolean;
    onAccept: () => void;
    onReject: () => void;
    // What the change is, so each button has a unique accessible name.
    label: string;
    className?: string;
}) {
    const acceptText = needsConfirm ? "Apply over newer edit" : "Accept";
    return (
        <div className={clsx("flex gap-1", className)}>
            {canAccept ? (
                <IconButton
                    label={`${acceptText}: ${label}`}
                    tooltip={acceptText}
                    icon={Check}
                    tone={needsConfirm ? "warning" : "success"}
                    disabled={busy}
                    onClick={(event) => {
                        event.stopPropagation();
                        onAccept();
                    }}
                />
            ) : null}
            <IconButton
                label={`Reject: ${label}`}
                tooltip="Reject"
                icon={X}
                tone="danger"
                disabled={busy}
                onClick={(event) => {
                    event.stopPropagation();
                    onReject();
                }}
            />
        </div>
    );
}
