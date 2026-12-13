import { Kind, type Usage, type UsageWindow } from "../../bindings/obvizard/internal/agent";
import { clockFormat } from "./format";
import { type Assistant, assistantShortName } from "./assistant";

export const labels = { fiveHour: "5-hour limit", sevenDay: "Weekly limit" } as const;
/** How the card title names each window: "Codex usage this week". */
export const periods = { fiveHour: "these 5 hours", sevenDay: "this week" } as const;
type WindowKey = keyof typeof labels;
interface StoredWindow extends UsageWindow {
    observedAt: number;
}

export type UsageSnapshot = Partial<Record<WindowKey, StoredWindow>>;

export const sources: Record<Assistant, { page: string; empty: string }> = {
    // Claude reports its limits during each check.
    [Kind.KindClaude]: {
        page: "https://claude.ai/settings/usage",
        empty: "Shown after your first check.",
    },
    // Codex only records them in the logs of your own Codex sessions: checks run by Obvizard leave none.
    [Kind.KindCodex]: {
        page: "https://chatgpt.com/codex/settings/usage",
        empty: "Shown once you use Codex.",
    },
};

const percentFormat = new Intl.NumberFormat("en", { maximumFractionDigits: 1 });

/** "Mon 15 Dec". */
const resetFormat = new Intl.DateTimeFormat("en-GB", {
    weekday: "short",
    day: "numeric",
    month: "short",
});
export const dateFormat = new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "short",
    hour: "2-digit",
    minute: "2-digit",
});

/** Merge new figures into a snapshot. A window without a percentage keeps the last one until it resets. */
export function mergeUsage(
    previousState: UsageSnapshot,
    usage: Usage | null | undefined,
    observedAt: number
) {
    const snapshot = { ...previousState };
    for (const key of Object.keys(labels) as WindowKey[]) {
        const incoming = usage?.[key];
        if (!incoming) {
            continue;
        }
        const previous = snapshot[key];
        snapshot[key] = {
            ...incoming,
            percent:
                incoming.percent ??
                (incoming.resetsAt !== undefined && incoming.resetsAt === previous?.resetsAt
                    ? previous?.percent
                    : undefined),
            observedAt,
        };
    }

    return snapshot;
}

export function describeUsage(state: UsageSnapshot, agent: Assistant, now: number) {
    const details: string[] = [];
    let shown: { key: WindowKey; percent?: number; status?: string; reset?: Date } | undefined;
    let lastUpdated = 0;
    for (const key of Object.keys(labels) as WindowKey[]) {
        const usage = state[key];
        if (!usage || !Number.isFinite(usage.observedAt)) {
            continue;
        }
        lastUpdated = Math.max(lastUpdated, usage.observedAt);
        const reset =
            typeof usage.resetsAt === "number" ? new Date(usage.resetsAt * 1000) : undefined;
        const resetTime = reset?.getTime() ?? 0;
        if (resetTime > 0 && resetTime <= now) {
            details.push(`${labels[key]}: reset since it was last seen`);
            continue;
        }
        const percent =
            typeof usage.percent === "number" &&
            Number.isFinite(usage.percent) &&
            usage.percent >= 0
                ? usage.percent
                : undefined;
        const value =
            percent !== undefined
                ? `${percentFormat.format(percent)}% used`
                : usage.status === "rejected"
                  ? "limit reached"
                  : usage.status === "allowed_warning"
                    ? "near the limit"
                    : "no figure yet";
        details.push(
            `${labels[key]}: ${value}${resetTime > 0 ? `, resets ${dateFormat.format(reset)}` : ""}`
        );
        const rank = (item?: { percent?: number; status?: string }) =>
            item?.status === "rejected"
                ? 1000
                : item?.status === "allowed_warning"
                  ? 500 + (item.percent ?? 0)
                  : (item?.percent ?? -1);
        const candidate = {
            key,
            percent,
            status: usage.status,
            reset: resetTime > 0 ? reset : undefined,
        };
        if (rank(candidate) > rank(shown)) {
            shown = candidate;
        }
    }

    const updated = new Date(lastUpdated);
    const sameDay = updated.toDateString() === new Date(now).toDateString();
    if (lastUpdated) {
        details.push(
            `Updated ${sameDay ? clockFormat.format(updated) : dateFormat.format(updated)}`
        );
    }

    // The card is one line and a bar: a note under it only when something needs a word.
    // The reset date lives in the tooltip.
    let note = lastUpdated ? "Limits reset" : sources[agent].empty;
    let summary = "";
    if (shown) {
        note =
            shown.status === "rejected"
                ? "Limit reached"
                : shown.status === "allowed_warning" || (shown.percent ?? 0) >= 80
                  ? "Running low"
                  : "";
        const value =
            shown.percent !== undefined
                ? `${percentFormat.format(shown.percent)}%`
                : note.toLowerCase() || "no figure yet";
        const reset = shown.reset ? ` · resets ${resetFormat.format(shown.reset)}` : "";
        summary = `${assistantShortName(agent)} usage ${periods[shown.key]}: ${value}${reset}`;
    }
    return { shown, note, tooltip: [summary, ...details].filter(Boolean).join("\n") };
}
