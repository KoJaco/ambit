import { useId, type ReactNode, type RefObject } from "react";
import { Overlay } from "./overlay";
import { CloseButton } from "./shortcuts-dialog";

// A card on a sheet's tinted body.
export const sheetCardClass = "rounded-[14px] border border-border bg-card shadow";

// The side-sheet frame, modelled on the Inbox: title with details in brackets, whole-sheet
// actions and close on the right, and a tinted body that holds card surfaces.
export function Sheet({
    title,
    meta,
    actions,
    closeLabel,
    closeRef,
    onClose,
    returnFocusRef,
    children,
}: {
    title: string;
    meta?: ReactNode;
    actions?: ReactNode;
    closeLabel: string;
    closeRef: RefObject<HTMLButtonElement | null>;
    onClose: () => void;
    returnFocusRef?: RefObject<HTMLElement | null>;
    children: ReactNode;
}) {
    const titleId = useId();
    return (
        <Overlay variant="sheet" labelledBy={titleId} onClose={onClose} returnFocusRef={returnFocusRef} initialFocusRef={closeRef}>
            <div className="flex items-center justify-between gap-2 border-b border-border px-5 py-3">
                <h2 id={titleId} className="min-w-0 truncate text-base font-semibold">
                    {title}
                    {meta ? <span className="font-normal text-muted-foreground"> ({meta})</span> : null}
                </h2>
                <div className="flex shrink-0 items-center gap-1">
                    {actions}
                    <CloseButton label={closeLabel} onClick={onClose} buttonRef={closeRef} />
                </div>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto rounded-bl-[20px] bg-background px-5 py-4">{children}</div>
        </Overlay>
    );
}
