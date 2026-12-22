import type { ReactNode } from "react";
import { CircleAlertIcon, TriangleAlertIcon } from "lucide-react";

// A warning or error on its own surface: icon on the left, text beside it. The icon and the
// title carry the meaning, so it never rests on colour alone.
export function Notice({ tone, title, role, children }: { tone: "warning" | "error"; title: string; role?: "alert"; children: ReactNode }) {
    const Icon = tone === "error" ? CircleAlertIcon : TriangleAlertIcon;
    return (
        <div
            role={role}
            className={`mt-2 flex gap-2 rounded-[10px] border p-2 text-xs ${tone === "error" ? "border-destructive/40 bg-destructive/10" : "border-[var(--ghost-changed)]/40 bg-[var(--ghost-changed)]/10"}`}
        >
            <Icon aria-hidden className={`mt-px size-4 shrink-0 ${tone === "error" ? "text-destructive" : "text-[var(--ghost-changed)]"}`} />
            <div className="min-w-0 break-words">
                <p className="font-semibold">{title}</p>
                {children}
            </div>
        </div>
    );
}
