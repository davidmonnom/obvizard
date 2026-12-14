import type { Consumption } from "../../bindings/obvizard/internal/agent";
import type { Usage } from "../../bindings/obvizard/internal/review";
import { formatDuration, plural } from "./format";

/** What a check or an answer used, as the assistant reported it. */

/** "950", "9.4k", "412k", "1.2M": a token count at a glance. */
export function compactCount(count: number): string {
    if (count < 1000) {
        return String(Math.round(count));
    }
    if (count < 1_000_000) {
        const thousands = count / 1000;
        return `${thousands < 10 ? Number(thousands.toFixed(1)) : Math.round(thousands)}k`;
    }
    return `${Number((count / 1_000_000).toFixed(1))}M`;
}

/** Every token read and written: what a comparison counts. */
export function tokensOf(consumption: Consumption): number {
    return (consumption.inputTokens ?? 0) + (consumption.outputTokens ?? 0);
}

/** Each figure the assistant reported, in words, without the zeros it didn't report. */
export function consumptionParts(consumption: Consumption, cost = true): string[] {
    const parts: string[] = [];
    const cached = consumption.cachedInputTokens ?? 0;
    if (consumption.inputTokens) {
        parts.push(
            `${compactCount(consumption.inputTokens)} tokens read` +
                (cached ? ` (${compactCount(cached)} from cache)` : "")
        );
    }
    if (consumption.outputTokens) {
        parts.push(`${compactCount(consumption.outputTokens)} written`);
    }
    if (consumption.turns) {
        parts.push(plural(consumption.turns, "turn", "turns"));
    }
    const obvizard = consumption.obvizardToolCalls ?? 0;
    const calls = consumption.toolCalls ?? 0;
    if (calls) {
        parts.push(
            obvizard
                ? `${obvizard} of ${plural(calls, "tool call", "tool calls")} to Obvizard's tools`
                : plural(calls, "tool call", "tool calls")
        );
    }
    if (consumption.durationMs) {
        parts.push(formatDuration(consumption.durationMs));
    }
    if (cost && consumption.costUsd) {
        parts.push(`about $${consumption.costUsd.toFixed(2)} at list prices`);
    }
    return parts;
}

/** "412k tokens read (380k from cache) · 9k written · 31 turns · …", or "" when nothing was reported. */
export function describeConsumption(consumption?: Consumption | null, cost = true): string {
    return consumption ? consumptionParts(consumption, cost).join(" · ") : "";
}

/** "54% fewer tokens", "2× the tokens", "about the same": this count against another. */
export function relativeChange(current: number, other: number): string {
    if (other <= 0) {
        return "";
    }
    const ratio = current / other;
    if (Math.abs(ratio - 1) < 0.05) {
        return "about as many tokens";
    }
    if (ratio < 1) {
        return `${Math.round((1 - ratio) * 100)}% fewer tokens`;
    }
    return ratio >= 2
        ? `${Number(ratio.toFixed(1))}× the tokens`
        : `${Math.round((ratio - 1) * 100)}% more tokens`;
}

function median(values: number[]): number {
    const sorted = [...values].sort((a, b) => a - b);
    const middle = Math.floor(sorted.length / 2);
    const upper = sorted[middle] ?? 0;
    return sorted.length % 2 ? upper : ((sorted[middle - 1] ?? upper) + upper) / 2;
}

export interface Group {
    median: number;
    count: number;
}

function group(values: number[]): Group | undefined {
    return values.length ? { median: median(values), count: values.length } : undefined;
}

/** How a check compares with the other saved checks that recorded what they used. */
export interface Comparison {
    others?: Group;
    /** Split by whether Obvizard's tools were offered, when both kinds exist. */
    withTools?: Group;
    withoutTools?: Group;
}

export function compareWithOthers(own: Usage, others: readonly Usage[]): Comparison {
    const totals = (checks: readonly Usage[]) =>
        checks.map((usage) => tokensOf(usage.total)).filter((count) => count > 0);
    // Each kind counts this check too, so its median says what that kind of check uses.
    const all = [...others, own];
    const withTools = group(totals(all.filter((usage) => usage.tools)));
    const withoutTools = group(totals(all.filter((usage) => !usage.tools)));
    const split = withTools && withoutTools;
    return {
        others: group(totals(others)),
        withTools: split ? withTools : undefined,
        withoutTools: split ? withoutTools : undefined,
    };
}

/** Reads a consumption saved with a run, which may come from an older version. */
export function isConsumption(value: unknown): value is Consumption {
    const c = value as Consumption | null;
    return (
        typeof c === "object" &&
        c !== null &&
        Number.isFinite(c.inputTokens) &&
        Number.isFinite(c.outputTokens)
    );
}
