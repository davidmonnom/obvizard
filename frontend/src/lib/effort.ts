import { Effort } from "../../bindings/obvizard/internal/review";
export const labels: Record<Exclude<Effort, Effort.$zero>, string> = {
    [Effort.EffortLow]: "Quick check",
    [Effort.EffortMedium]: "Standard check",
    [Effort.EffortHigh]: "Thorough check",
};
export type Level = keyof typeof labels;

export function isLevel(value: string | undefined): value is Level {
    return value !== undefined && Object.hasOwn(labels, value);
}

export const levels = Object.keys(labels).filter(isLevel);

export function initialEffort(saved: string | undefined): Level {
    return isLevel(saved) ? saved : Effort.EffortLow;
}

/** "Quick", "Standard" or "Thorough". */
export function effortName(level: string | undefined): string | undefined {
    return isLevel(level) ? labels[level].replace(/ check$/, "") : undefined;
}
