import { Handle, Position, type Node, type NodeProps } from "@xyflow/react";
import clsx from "clsx";
import { ChevronRight, Lock, Maximize2, Ungroup } from "lucide-react";
import { Link } from "react-router";
import type { SchemaColumn, TypeMixEntry } from "../api";
import type { CanvasNodeType } from "../canvas-presentation";
import { fullSummaryText } from "../node-card-summary";
import type { ExternalNodeData } from "./flow/external-node";
import { AgentChip } from "./agent-chip";
import { StatusIcon } from "./status-icon";
import { Tooltip } from "./tooltip";
import {
    nodeDotClass,
    nodeGlyphClass,
    resolveIconComponent,
    resolveNodeColor,
    statusLabel,
    type ColorToken,
} from "../node-presentation";

export type ArchNodeData = {
    name: string;
    type: string;
    status: string;
    protected: boolean;
    assigned?: boolean;
    // Set only on edge stubs (type "external").
    external?: ExternalNodeData;
    icon?: string;
    color?: string;
    renderer?: string;
    schema?: SchemaColumn[];
    childCount?: number;
    typeMix?: TypeMixEntry[];
    internalRelCount?: number;
    expanded?: boolean;
    // Container tint level, 1 for a top-level open group, 2 for one nested inside it.
    depth?: number;
    // Smallest size a container may be resized to (its members plus padding).
    minWidth?: number;
    minHeight?: number;
    // Called once when the architect finishes resizing an open group.
    onResizeGroup?: (
        id: string,
        size: { width: number; height: number },
    ) => void;
    // Stable callback from the canvas; toggles group/summary for one node.
    onToggleMode?: (id: string) => void;
    // Opens the ungroup form for a group (summary card or container header).
    onUngroup?: (id: string) => void;
    // Set only on ghost-preview nodes (type "ghost"): a pending new node, never real model data.
    ghost?: { container: boolean };
    // True while this node is open in the inspector (persists after the canvas selection clears).
    inspected?: boolean;
    // True while a dragged node would be dropped into this group or summary card.
    dropTarget?: boolean;
};

export type ArchNode = Node<ArchNodeData, CanvasNodeType>;

// One cell of the stacked card's summary surface: a figure over a short label.
function Stat({
    value,
    label,
    title,
}: {
    value: number;
    label: string;
    title: string;
}) {
    return (
        <div
            className="min-w-0 rounded-[10px] bg-accent/60 px-2 py-1.5 tabular-nums"
            title={title}
        >
            <div className="text-sm font-medium leading-none text-foreground">
                {value}
            </div>
            <div className="mt-1 truncate text-[10px] leading-none">
                {label}
            </div>
        </div>
    );
}

function HeaderGlyph({
    iconId,
    colorToken,
}: {
    iconId?: string;
    colorToken: ColorToken;
}) {
    if (iconId) {
        const Icon = resolveIconComponent(iconId);
        return (
            <span className={nodeGlyphClass(colorToken)} aria-hidden>
                <Icon className="size-4" strokeWidth={2} />
            </span>
        );
    }
    return <div className={nodeDotClass(colorToken)} aria-hidden />;
}

export function NodeCard({ id, data, selected }: NodeProps<ArchNode>) {
    const colorToken = resolveNodeColor(data.type, data.color);
    const childCount = data.childCount ?? 0;
    const stacked = childCount > 0;

    return (
        <div className="relative w-[220px] select-none">
            {stacked ? (
                <>
                    <div
                        aria-hidden
                        className="absolute inset-0 translate-x-2 translate-y-2 rounded-[16px] border border-border bg-[var(--sheet-2)]"
                    />
                    <div
                        aria-hidden
                        className="absolute inset-0 translate-x-1 translate-y-1 rounded-[16px] border border-border bg-[var(--sheet-1)]"
                    />
                </>
            ) : null}
            <div
                className={clsx(
                    "relative rounded-[14px] border bg-card transition-colors",
                    selected
                        ? "border-[1.5px] border-primary shadow-[0_0_0_4px_var(--selection-ring)]"
                        : "border-border hover:border-foreground/25",
                    data.inspected && "inspected-ring",
                    data.dropTarget && "drop-target-ring",
                )}
            >
                <Handle type="target" position={Position.Left} />
                <div className="flex flex-col items-start gap-2.5 px-3 py-2.5">
                    <div className="mt-0.5 flex items-center justify-between w-full">
                        <div className="inline-flex items-center gap-x-2 w-full">
                            <HeaderGlyph
                                iconId={data.icon}
                                colorToken={colorToken}
                            />
                            <div className="truncate text-xs text-foreground/50 capitalize">
                                {data.type} · {statusLabel(data.status)}
                            </div>
                        </div>
                        <span title={statusLabel(data.status)}>
                            <StatusIcon status={data.status} />
                        </span>
                    </div>

                    <div className="min-w-0 flex-1 w-full">
                        <div className="flex items-center gap-1.5 w-full whitespace-normal">
                            <span
                                className="truncate text-sm font-medium text-foreground w-full"
                                title={data.name}
                            >
                                {data.name}
                            </span>
                            <div>
                                {data.assigned ? <AgentChip /> : null}
                                {data.protected ? (
                                    <Lock
                                        className="size-3 shrink-0 text-muted-foreground"
                                        aria-label="Protected"
                                    />
                                ) : null}
                            </div>
                        </div>
                        <div
                            className="truncate font-mono text-[10px] text-muted-foreground"
                            title="Node id"
                        >
                            {id}
                        </div>
                    </div>
                </div>
                {stacked ? (
                    <div className="flex flex-col text-xs text-muted-foreground mt-1">
                        <div className="grid grid-cols-3 gap-1 px-3 pb-2.5">
                            <Stat
                                value={childCount}
                                label="Children"
                                title="Direct children"
                            />
                            <Stat
                                value={data.internalRelCount ?? 0}
                                label="Internal"
                                title="Relationships hidden inside this node"
                            />
                            <Stat
                                value={
                                    data.typeMix?.length === 1
                                        ? data.typeMix[0].count
                                        : (data.typeMix?.length ?? 0)
                                }
                                label={
                                    data.typeMix?.length === 1
                                        ? data.typeMix[0].type || "untyped"
                                        : "Types"
                                }
                                title={fullSummaryText(data.typeMix) || "Types"}
                            />
                        </div>
                        <div className="flex items-center justify-end gap-1 border-t border-border px-3 py-1.5">
                            {data.onToggleMode ? (
                                <Tooltip label="Expand">
                                    <button
                                        type="button"
                                        aria-label={`Expand ${data.name}`}
                                        aria-expanded={false}
                                        className="nodrag nopan flex size-6 shrink-0 items-center justify-center rounded-md hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary"
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            data.onToggleMode?.(id);
                                        }}
                                        onDoubleClick={(event) =>
                                            event.stopPropagation()
                                        }
                                    >
                                        <Maximize2
                                            className="size-3.5"
                                            aria-hidden
                                        />
                                    </button>
                                </Tooltip>
                            ) : null}
                            {data.onUngroup ? (
                                <Tooltip label="Ungroup">
                                    <button
                                        type="button"
                                        aria-label={`Ungroup ${data.name}`}
                                        className="nodrag nopan flex size-6 shrink-0 items-center justify-center rounded-md hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary"
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            data.onUngroup?.(id);
                                        }}
                                        onDoubleClick={(event) =>
                                            event.stopPropagation()
                                        }
                                    >
                                        <Ungroup
                                            className="size-4"
                                            aria-hidden
                                        />
                                    </button>
                                </Tooltip>
                            ) : null}
                            <Link
                                to={`/node/${id}`}
                                aria-label={`Open ${data.name}`}
                                className="nodrag nopan ml-auto flex h-6 items-center rounded-md px-1.5 font-medium hover:bg-muted hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary"
                                onClick={(event) => event.stopPropagation()}
                                onDoubleClick={(event) =>
                                    event.stopPropagation()
                                }
                            >
                                Open{" "}
                                <ChevronRight className="size-3" aria-hidden />
                            </Link>
                        </div>
                    </div>
                ) : null}
                <Handle type="source" position={Position.Right} />
            </div>
        </div>
    );
}

export default NodeCard;
