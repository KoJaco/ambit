import { BanIcon, BotIcon, CircleCheckIcon, CircleDashedIcon, CircleIcon, EyeIcon, FileTextIcon, LoaderIcon, type LucideIcon } from "lucide-react";
import { statusTone } from "../node-presentation";

const STATUS_ICON: Record<string, LucideIcon> = {
    draft: CircleDashedIcon,
    specified: FileTextIcon,
    assigned: BotIcon,
    in_progress: LoaderIcon,
    needs_review: EyeIcon,
    done: CircleCheckIcon,
    blocked: BanIcon,
};

// One icon per node status, in the status tone. Decorative: the status is always in words nearby.
export function StatusIcon({ status, className = "size-4" }: { status: string; className?: string }) {
    const Icon = STATUS_ICON[status] ?? CircleIcon;
    return <Icon aria-hidden className={`shrink-0 ${className}`} style={{ color: `var(--node-${statusTone(status)})` }} />;
}
