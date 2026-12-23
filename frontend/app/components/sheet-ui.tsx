import clsx from "clsx";
import { ChevronDownIcon, type LucideIcon } from "lucide-react";
import type { ButtonHTMLAttributes, ReactNode, Ref } from "react";
import { nodeGlyphClass, resolveIconComponent, resolveNodeColor } from "../node-presentation";
import { Collapsible } from "./collapsible";
import { sheetCardClass } from "./sheet";
import { Tooltip } from "./tooltip";

// Shared building blocks for every side panel, so surfaces, collapsibles, checkboxes and
// icon buttons look and behave the same everywhere.

export function SheetCard({ as: Tag = "div", className, children, ...rest }: { as?: "div" | "li" | "section"; className?: string; children: ReactNode } & React.HTMLAttributes<HTMLElement>) {
    return (
        <Tag className={clsx(sheetCardClass, className)} {...(rest as object)}>
            {children}
        </Tag>
    );
}

// A card surface (border kept, no divider inside) with a header button that expands a body. The chevron sits at the far right.
export function SheetSection({
    title,
    summary,
    open,
    onToggle,
    id,
    flat = false,
    nested = false,
    children,
}: {
    title: ReactNode;
    summary?: ReactNode;
    open: boolean;
    onToggle: () => void;
    id: string;
    flat?: boolean;
    // Sits inside another card: its radius is the parent's minus the gap between them.
    nested?: boolean;
    children: ReactNode;
}) {
    return (
        <div className={clsx("shrink-0", !flat && (nested ? "rounded-lg border border-border bg-accent/25" : sheetCardClass))}>
            <button
                type="button"
                aria-expanded={open}
                aria-controls={id}
                onClick={onToggle}
                className={clsx(
                    "flex w-full items-center justify-between gap-3 px-3 py-2.5 text-left text-sm font-medium hover:bg-accent/50 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
                    !flat && (nested ? (open ? "rounded-t-[7px]" : "rounded-[7px]") : open ? "rounded-t-[14px]" : "rounded-[14px]"),
                )}
            >
                <span className="flex min-w-0 flex-col gap-1">
                    <span>{title}</span>
                    {open ? null : summary}
                </span>
                <ChevronDownIcon className={clsx("size-4 shrink-0 text-muted-foreground transition-transform duration-200 motion-reduce:transition-none", open && "rotate-180")} aria-hidden />
            </button>
            <Collapsible open={open} id={id}>
                <div className="px-3 pt-1 pb-3">{children}</div>
            </Collapsible>
        </div>
    );
}

const checkboxClass = "size-4 shrink-0 accent-[var(--color-primary)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring";

export function SheetCheckbox(props: Omit<React.InputHTMLAttributes<HTMLInputElement>, "type">) {
    return <input {...props} type="checkbox" className={clsx(checkboxClass, props.className)} />;
}

// Round 32px icon button with a tooltip. `label` is the accessible name and the tooltip.
export function IconButton({
    label,
    icon: Icon,
    tone = "plain",
    tooltip,
    pressed,
    buttonRef,
    ...rest
}: {
    label: string;
    icon: LucideIcon;
    tone?: "plain" | "primary" | "danger" | "success" | "warning";
    // Shorter tooltip when the accessible name carries more (for example the item acted on).
    tooltip?: string;
    pressed?: boolean;
    buttonRef?: Ref<HTMLButtonElement>;
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "children" | "aria-label">) {
    return (
        <Tooltip label={tooltip ?? label}>
            <button
                ref={buttonRef}
                type="button"
                aria-label={label}
                aria-pressed={pressed}
                {...rest}
                className={clsx(
                    "inline-flex size-8 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50",
                    tone === "primary" && "bg-primary text-primary-foreground hover:opacity-90",
                    tone === "danger" && "text-destructive hover:bg-destructive/10",
                    tone === "success" && "text-emerald-700 hover:bg-emerald-500/10 dark:text-emerald-400",
                    tone === "warning" && "text-amber-700 hover:bg-amber-500/10 dark:text-amber-400",
                    tone === "plain" && (pressed ? "bg-accent text-foreground ring-1 ring-inset ring-border" : "text-foreground hover:bg-accent hover:ring-1 hover:ring-inset hover:ring-border"),
                    rest.className,
                )}
            >
                <Icon className="size-4" aria-hidden />
            </button>
        </Tooltip>
    );
}

export function Chip({ children, tone = "muted", className }: { children: ReactNode; tone?: "muted" | "primary" | "warning"; className?: string }) {
    return (
        <span
            className={clsx(
                "inline-flex items-center rounded-full px-1.5 py-0.5 text-[10px] font-medium uppercase tracking-wide",
                tone === "muted" && "bg-muted text-muted-foreground",
                tone === "primary" && "bg-primary/10 text-[color-mix(in_oklab,var(--primary)_75%,black)] dark:text-primary",
                tone === "warning" && "bg-amber-500/15 text-amber-900 dark:text-amber-300",
                className,
            )}
        >
            {children}
        </span>
    );
}

export type NodeLike = { id: string; name: string; type?: string; icon?: string; color?: string };

export function NodeGlyph({ node, size = "1.5rem" }: { node: Pick<NodeLike, "type" | "icon" | "color">; size?: string }) {
    const Icon = resolveIconComponent(node.icon);
    return (
        <span className={nodeGlyphClass(resolveNodeColor(node.type ?? "", node.color))} style={{ width: size, height: size, borderRadius: "0.375rem" }} aria-hidden>
            <Icon className="size-3.5" strokeWidth={2} />
        </span>
    );
}

// Glyph, name and mono id on one line; the same row everywhere a node is listed.
export function NodeRow({ node, trailing, className }: { node: NodeLike; trailing?: ReactNode; className?: string }) {
    return (
        <span className={clsx("flex min-w-0 items-center gap-2", className)}>
            <NodeGlyph node={node} />
            <span className="min-w-0 flex-1 truncate">{node.name}</span>
            <span className="shrink-0 font-mono text-[10px] text-muted-foreground">{node.id}</span>
            {trailing}
        </span>
    );
}
