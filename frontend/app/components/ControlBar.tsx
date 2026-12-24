import clsx from "clsx";
import {
    useEffect,
    useRef,
    useState,
    useSyncExternalStore,
    type ReactNode,
    type Ref,
} from "react";
import { Tooltip } from "./tooltip";
import type { ControlBarTool } from "./types";
import {
    BookOpenIcon,
    ClipboardCheckIcon,
    HandGrabIcon,
    KeyboardIcon,
    LayoutGridIcon,
    NetworkIcon,
    ListChecksIcon,
    ShieldCheckIcon,
    WorkflowIcon,
    MinusIcon,
    MousePointer2Icon,
    PlusIcon,
    RouteIcon,
    RedoIcon,
    ScanSearchIcon,
    UndoIcon,
    InboxIcon,
    SearchIcon,
} from "lucide-react";
import { StructurePanel } from "./structure-panel";
import { ShortcutsDialog } from "./shortcuts-dialog";
import { DocsSheet } from "./docs-sheet";
import { ProjectRulesSheet } from "./project-rules";
import { MethodSheet } from "./method-sheet";
import { ModelCheckSheet } from "./model-check-sheet";
import { RunPlanSheet } from "./run-plan-sheet";
import { InboxSheet } from "./inbox-sheet";
import { NodeSearchSheet } from "./node-search-sheet";
import { useInboxCount } from "../hooks/use-inbox-count";
import { StageControl } from "./stage-control";
import { groupButtonLabel } from "../canvas-structure";
import {
    barStore,
    escapeAction,
    focusAfterTransition,
    resolveBarMode,
} from "../bottom-bar";
import { useShortcuts } from "../hooks/use-shortcuts";
import {
    detectPlatform,
    withShortcut,
    type Platform,
    type ShortcutId,
} from "../shortcuts";
import styles from "./overlay.module.css";

type Panel =
    | "shortcuts"
    | "docs"
    | "rules"
    | "method"
    | "check"
    | "plan"
    | "inbox"
    | "search";

type ControlButtonConfig = {
    tool: ControlBarTool;
    label: string;
    displayTitle?: string;
    shortcut?: ShortcutId;
};

type ControlButtonGroupKeys = "zoom" | "interaction" | "history";

const CONTROL_BUTTON_GROUPS: Record<
    ControlButtonGroupKeys,
    ControlButtonConfig[]
> = {
    interaction: [
        {
            tool: "grab",
            label: "Grab tool",
            displayTitle: "Grab",
            shortcut: "tool-grab",
        },
        {
            tool: "pointer",
            label: "Pointer tool",
            displayTitle: "Pointer",
            shortcut: "tool-pointer",
        },
    ],
    history: [
        { tool: "undo", label: "Undo", displayTitle: "Undo", shortcut: "undo" },
        { tool: "redo", label: "Redo", displayTitle: "Redo", shortcut: "redo" },
    ],
    zoom: [
        {
            tool: "zoom-in",
            label: "Zoom in",
            displayTitle: "Zoom in",
            shortcut: "zoom-in",
        },
        {
            tool: "zoom-out",
            label: "Zoom out",
            displayTitle: "Zoom out",
            shortcut: "zoom-out",
        },
        {
            tool: "recenter",
            label: "Re-center",
            displayTitle: "Re-center",
            shortcut: "fit-view",
        },
        {
            tool: "tidy",
            label: "Tidy layout",
            displayTitle: "Tidy layout",
            shortcut: "tidy-layout",
        },
        {
            tool: "hubs",
            label: "Hub stubs",
            displayTitle: "Show links to hub nodes as stubs",
        },
    ],
};

function GetControlBarIcon({ tool }: { tool: ControlBarTool }) {
    switch (tool) {
        case "zoom-in":
            return <PlusIcon className="w-4 h-4" />;
        case "zoom-out":
            return <MinusIcon className="w-4 h-4" />;

        case "grab":
            return <HandGrabIcon className="w-4 h-4" />;
        case "pointer":
            return <MousePointer2Icon className="w-4 h-4" />;
        case "undo":
            return <UndoIcon className="w-4 h-4" />;
        case "redo":
            return <RedoIcon className="w-4 h-4" />;
        case "recenter":
            return <ScanSearchIcon className="w-4 h-4" />;
        case "tidy":
            return <LayoutGridIcon className="w-4 h-4" />;
        case "hubs":
            return <NetworkIcon className="w-4 h-4" />;

        default:
            return null;
    }
}

const focusRing =
    "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary";

// Transparent at rest, subtle hover, primary fill only for the selected tool.
function BarButton({
    label,
    tooltip,
    selected,
    pressed,
    disabled,
    onClick,
    buttonRef,
    haspopup,
    children,
}: {
    label: string;
    tooltip: string;
    selected?: boolean;
    pressed?: boolean;
    disabled?: boolean;
    onClick: () => void;
    buttonRef?: Ref<HTMLButtonElement>;
    haspopup?: "dialog";
    children: ReactNode;
}) {
    return (
        <Tooltip label={tooltip}>
            <button
                ref={buttonRef}
                type="button"
                aria-label={label}
                aria-pressed={pressed}
                aria-haspopup={haspopup}
                disabled={disabled}
                onClick={onClick}
                className={clsx(
                    "inline-flex h-8 w-8 items-center justify-center rounded-xl",
                    selected
                        ? "bg-primary text-primary-foreground"
                        : "bg-transparent text-foreground hover:bg-accent hover:ring-1 hover:ring-inset hover:ring-border",
                    disabled &&
                        "cursor-not-allowed opacity-40 hover:bg-transparent hover:ring-0",
                    focusRing,
                )}
            >
                {children}
            </button>
        </Tooltip>
    );
}

// Count circle above and right of a bar icon. The button's label carries the number for
// screen readers, so this is hidden from them.
function CountBadge({ count }: { count: number }) {
    if (count <= 0) return null;
    return (
        <span
            aria-hidden
            className="pointer-events-none absolute -top-1 -right-1 inline-flex min-w-4 items-center justify-center rounded-full bg-primary px-1 text-[10px] leading-4 font-semibold text-primary-foreground"
        >
            {count > 99 ? "99+" : count}
        </span>
    );
}

const pillClass =
    "pointer-events-auto flex h-12 items-center rounded-full border border-foreground/25 bg-background/90 backdrop-blur px-2";
const barButtonClass =
    "inline-flex h-7 min-w-6 items-center justify-center rounded-full px-3 text-[11px] font-medium disabled:opacity-50 " +
    focusRing;

export function ControlBar({
    selectedTool,
    onSelectTool,
    onRecenter,
    onTidy,
    hubStubs = false,
    onToggleHubStubs,
    onZoomOut,
    onZoomIn,
    onUndo,
    onRedo,
    onDelete,
    undoLabel,
    redoLabel,
    reviewCount = 0,
    onOpenReview,
    externalVersion = 0,
}: {
    selectedTool: ControlBarTool;
    onSelectTool: (tool: ControlBarTool) => void;
    onRecenter?: () => void;
    // Re-run the automatic layout on the level on screen.
    onTidy?: () => void;
    // Experiment: links to hub nodes drawn as stubs.
    hubStubs?: boolean;
    onToggleHubStubs?: () => void;
    onZoomOut?: () => void;
    onZoomIn?: () => void;
    onUndo?: () => void;
    onRedo?: () => void;
    // Delete/Backspace on the selected edge or node; undefined when nothing is selected.
    onDelete?: () => void;
    // What the next undo/redo would change, for the tooltip.
    undoLabel?: string | null;
    redoLabel?: string | null;
    // Proposals waiting for review; the Review entry shows only when there are some.
    reviewCount?: number;
    onOpenReview?: () => void;
    // Bumped by the app on model-changed events, so the stage chip and Method sheet refetch after outside changes.
    externalVersion?: number;
}) {
    const session = useSyncExternalStore(
        barStore.subscribe,
        barStore.get,
        barStore.getServerSnapshot,
    );
    const mode = resolveBarMode(session);
    const [panel, setPanel] = useState<null | Panel>(null);
    // Bumped when the method or stage changes so the stage chip refetches (no SSE for config).
    const [configVersion, setConfigVersion] = useState(0);
    const [platform, setPlatform] = useState<Platform>("other");
    const shortcutsButtonRef = useRef<HTMLButtonElement>(null);
    const docsButtonRef = useRef<HTMLButtonElement>(null);
    const rulesButtonRef = useRef<HTMLButtonElement>(null);
    const methodButtonRef = useRef<HTMLButtonElement>(null);
    const checkButtonRef = useRef<HTMLButtonElement>(null);
    const planButtonRef = useRef<HTMLButtonElement>(null);
    const inboxButtonRef = useRef<HTMLButtonElement>(null);
    const searchButtonRef = useRef<HTMLButtonElement>(null);
    const groupButtonRef = useRef<HTMLButtonElement>(null);
    const toolbarRef = useRef<HTMLDivElement>(null);
    const prevMode = useRef(mode);
    // Remember which button opened the dialog so focus goes back to it, even for the `?` key.
    const lastPanelOpener = useRef<HTMLButtonElement | null>(null);

    useEffect(() => {
        setPlatform(detectPlatform(navigator));
    }, []);

    // Restore focus to the bar's equivalent control when a form closes and the bar swaps back.
    useEffect(() => {
        const target = focusAfterTransition(prevMode.current, mode);
        prevMode.current = mode;
        if (target === "group-button") groupButtonRef.current?.focus();
        else if (target === "selected-tool")
            toolbarRef.current
                ?.querySelector<HTMLElement>("[aria-pressed=true]")
                ?.focus();
    }, [mode]);

    // Ledger actions taken in the Inbox emit no model event, so closing it also recounts.
    const [inboxClosed, setInboxClosed] = useState(0);
    const waiting = useInboxCount(externalVersion + inboxClosed);

    function handleButtonClick(tool: ControlBarTool) {
        switch (tool) {
            case "undo":
                onUndo?.();
                return;
            case "redo":
                onRedo?.();
                return;
            case "grab":
            case "pointer":
                onSelectTool(tool);
                return;
            case "zoom-in":
                onZoomIn?.();
                return;
            case "zoom-out":
                onZoomOut?.();
                return;
            case "recenter":
                onRecenter?.();
                return;
            case "tidy":
                onTidy?.();
                return;
            case "hubs":
                onToggleHubStubs?.();
                return;
            default:
                return;
        }
    }

    function openPanel(next: Panel, opener: HTMLButtonElement | null) {
        lastPanelOpener.current = opener;
        setPanel(next);
    }

    useShortcuts(
        {
            "tool-pointer": () => onSelectTool("pointer"),
            "tool-grab": () => onSelectTool("grab"),
            undo: onUndo,
            redo: onRedo,
            delete: onDelete,
            "zoom-in": onZoomIn,
            "zoom-out": onZoomOut,
            "fit-view": onRecenter,
            "tidy-layout": onTidy,
            "open-shortcuts": () =>
                openPanel("shortcuts", shortcutsButtonRef.current),
            close: () => {
                const action = escapeAction(mode);
                if (action === "clear-selection") session.onClearSelection();
                else if (action === "cancel-request") session.onCancel();
            },
        },
        { dialogOpen: panel !== null, platform },
    );

    const isDisabled = (tool: ControlBarTool) =>
        (tool === "undo" && !onUndo) || (tool === "redo" && !onRedo);

    let content: ReactNode;
    if (mode === "group" || mode === "ungroup") {
        content = session.request ? (
            <StructurePanel
                key={mode}
                request={session.request}
                busy={session.busy}
                onConfirm={session.onConfirm}
                onCancel={session.onCancel}
            />
        ) : null;
    } else if (mode === "selection") {
        content = (
            <div
                role="group"
                aria-label="Selection"
                className="flex items-center gap-2 px-2 text-[11px] text-foreground"
            >
                <span className="font-medium" aria-live="polite">
                    {session.selectedCount} selected
                </span>
                <button
                    ref={groupButtonRef}
                    type="button"
                    aria-label={groupButtonLabel(session.selectedCount)}
                    onClick={(event) =>
                        session.onOpenGroup(event.currentTarget)
                    }
                    className={`${barButtonClass} bg-primary text-primary-foreground`}
                >
                    Group
                </button>
                <button
                    type="button"
                    aria-label="Clear selection"
                    onClick={session.onClearSelection}
                    className={`${barButtonClass} border border-border hover:bg-accent`}
                >
                    Cancel
                </button>
            </div>
        );
    } else {
        content = (
            <div
                ref={toolbarRef}
                role="toolbar"
                aria-label="Canvas tools"
                className="flex items-center"
            >
                {Object.entries(CONTROL_BUTTON_GROUPS).map(
                    ([groupKey, groupButtons]) => (
                        <div
                            key={groupKey}
                            className="mr-2 flex items-center gap-0.5"
                        >
                            {groupButtons.map(
                                ({ tool, label, displayTitle, shortcut }) => {
                                    const isTool =
                                        tool === "grab" || tool === "pointer";
                                    const detail =
                                        tool === "undo"
                                            ? undoLabel
                                            : tool === "redo"
                                              ? redoLabel
                                              : null;
                                    const title = detail
                                        ? `${displayTitle ?? label}: ${detail}`
                                        : (displayTitle ?? label);
                                    return (
                                        <BarButton
                                            key={tool}
                                            label={label}
                                            tooltip={
                                                shortcut
                                                    ? withShortcut(
                                                          title,
                                                          shortcut,
                                                          platform,
                                                      )
                                                    : title
                                            }
                                            selected={
                                                (isTool && selectedTool === tool) ||
                                                (tool === "hubs" && hubStubs)
                                            }
                                            pressed={
                                                isTool
                                                    ? selectedTool === tool
                                                    : tool === "hubs"
                                                      ? hubStubs
                                                      : undefined
                                            }
                                            disabled={isDisabled(tool)}
                                            onClick={() =>
                                                handleButtonClick(tool)
                                            }
                                        >
                                            <GetControlBarIcon tool={tool} />
                                        </BarButton>
                                    );
                                },
                            )}
                        </div>
                    ),
                )}
                <div className="ml-2 mr-4">
                    <StageControl
                        version={configVersion + externalVersion}
                        onChanged={() => setConfigVersion((n) => n + 1)}
                        onOpenCheck={() =>
                            openPanel("check", checkButtonRef.current)
                        }
                    />
                </div>
                <div className="flex items-center gap-0.5">
                    {reviewCount > 0 && onOpenReview ? (
                        <span className="relative inline-flex">
                            <BarButton
                                label={`Review, ${reviewCount} pending ${reviewCount === 1 ? "proposal" : "proposals"}`}
                                tooltip="Review proposals"
                                onClick={onOpenReview}
                            >
                                <ClipboardCheckIcon className="h-4 w-4" />
                            </BarButton>
                            <CountBadge count={reviewCount} />
                        </span>
                    ) : null}
                    <BarButton
                        label="Method"
                        tooltip="Method"
                        buttonRef={methodButtonRef}
                        haspopup="dialog"
                        onClick={() =>
                            openPanel("method", methodButtonRef.current)
                        }
                    >
                        <WorkflowIcon className="h-4 w-4" />
                    </BarButton>
                    <BarButton
                        label="Model check"
                        tooltip="Model check"
                        buttonRef={checkButtonRef}
                        haspopup="dialog"
                        onClick={() =>
                            openPanel("check", checkButtonRef.current)
                        }
                    >
                        <ShieldCheckIcon className="h-4 w-4" />
                    </BarButton>
                    <BarButton
                        label="Run plan"
                        tooltip="Run plan"
                        buttonRef={planButtonRef}
                        haspopup="dialog"
                        onClick={() => openPanel("plan", planButtonRef.current)}
                    >
                        <RouteIcon className="h-4 w-4" />
                    </BarButton>
                    <BarButton
                        label="Find a node"
                        tooltip="Find a node by name or id"
                        buttonRef={searchButtonRef}
                        haspopup="dialog"
                        onClick={() => openPanel("search", searchButtonRef.current)}
                    >
                        <SearchIcon className="h-4 w-4" />
                    </BarButton>
                    <span className="relative inline-flex">
                        <BarButton
                            label={
                                waiting > 0
                                    ? `Inbox, ${waiting} waiting`
                                    : "Inbox"
                            }
                            tooltip="Inbox"
                            buttonRef={inboxButtonRef}
                            haspopup="dialog"
                            onClick={() =>
                                openPanel("inbox", inboxButtonRef.current)
                            }
                        >
                            <InboxIcon className="h-4 w-4" />
                        </BarButton>
                        <CountBadge count={waiting} />
                    </span>
                    <BarButton
                        label="Project rules"
                        tooltip="Project rules"
                        buttonRef={rulesButtonRef}
                        haspopup="dialog"
                        onClick={() =>
                            openPanel("rules", rulesButtonRef.current)
                        }
                    >
                        <ListChecksIcon className="h-4 w-4" />
                    </BarButton>
                    <BarButton
                        label="Keyboard shortcuts"
                        tooltip={withShortcut(
                            "Keyboard shortcuts",
                            "open-shortcuts",
                            platform,
                        )}
                        buttonRef={shortcutsButtonRef}
                        haspopup="dialog"
                        onClick={() =>
                            openPanel("shortcuts", shortcutsButtonRef.current)
                        }
                    >
                        <KeyboardIcon className="h-4 w-4" />
                    </BarButton>
                    <BarButton
                        label="Documentation"
                        tooltip="Documentation"
                        buttonRef={docsButtonRef}
                        haspopup="dialog"
                        onClick={() => openPanel("docs", docsButtonRef.current)}
                    >
                        <BookOpenIcon className="h-4 w-4" />
                    </BarButton>
                </div>
            </div>
        );
    }

    return (
        <div className="pointer-events-none flex justify-center">
            <div className={pillClass}>
                {/* Keyed by mode so each swap replays the short fade/slide (off for reduced motion). */}
                <div key={mode} className={styles.barSwap}>
                    {content}
                </div>
            </div>
            {panel === "shortcuts" ? (
                <ShortcutsDialog
                    platform={platform}
                    onClose={() => setPanel(null)}
                    returnFocusRef={lastPanelOpener}
                />
            ) : null}
            {panel === "rules" ? (
                <ProjectRulesSheet
                    onClose={() => setPanel(null)}
                    returnFocusRef={lastPanelOpener}
                />
            ) : null}
            {panel === "method" ? (
                <MethodSheet
                    version={configVersion + externalVersion}
                    onClose={() => setPanel(null)}
                    onChanged={() => setConfigVersion((n) => n + 1)}
                    returnFocusRef={lastPanelOpener}
                />
            ) : null}
            {panel === "check" ? (
                <ModelCheckSheet
                    onClose={() => setPanel(null)}
                    returnFocusRef={lastPanelOpener}
                />
            ) : null}
            {panel === "plan" ? (
                <RunPlanSheet
                    onClose={() => setPanel(null)}
                    returnFocusRef={lastPanelOpener}
                    version={externalVersion}
                />
            ) : null}
            {panel === "search" ? <NodeSearchSheet onClose={() => setPanel(null)} returnFocusRef={lastPanelOpener} /> : null}
            {panel === "inbox" ? (
                <InboxSheet
                    onClose={() => {
                        setPanel(null);
                        setInboxClosed((n) => n + 1);
                    }}
                    returnFocusRef={lastPanelOpener}
                    version={externalVersion}
                />
            ) : null}
            {panel === "docs" ? (
                <DocsSheet
                    onClose={() => setPanel(null)}
                    onOpenShortcuts={() =>
                        openPanel("shortcuts", shortcutsButtonRef.current)
                    }
                    returnFocusRef={lastPanelOpener}
                />
            ) : null}
        </div>
    );
}

export default ControlBar;
