import type { Finding } from "../../bindings/obvizard/internal/review";

/**
 * What the person decided about a finding. Saved with the report, and carried to the next check
 * of the same pull request while the finding is still reported.
 */
export type Triage = "handled" | "dismissed";

export const triageLabels: Record<Triage, string> = {
    handled: "Handled",
    dismissed: "Not an issue",
};

export function isTriage(value: unknown): value is Triage {
    return value === "handled" || value === "dismissed";
}

/** A finding as remembered from the previous check, enough to say what changed since. */
export interface PastFinding {
    id: string;
    title: string;
    path: string;
    repository?: string;
}

type Located = Pick<Finding, "path" | "title"> & { repository?: string };

function normalized(title: string): string {
    return title
        .toLowerCase()
        .replace(/[^\p{L}\p{N}]+/gu, " ")
        .trim();
}

/** Stable within one report, and the same across checks when the assistant words it the same way. */
export function findingId(finding: Located): string {
    return [finding.repository ?? "", finding.path, normalized(finding.title)].join("\n");
}

function words(title: string): Set<string> {
    return new Set(
        normalized(title)
            .split(" ")
            .filter((word) => word.length > 2)
    );
}

/**
 * Whether two checks report the same problem. Assistants reword their titles from one check to the
 * next, so the same file with mostly the same words counts as the same finding.
 */
export function sameFinding(a: Located, b: Located): boolean {
    if ((a.repository ?? "") !== (b.repository ?? "") || a.path !== b.path) {
        return false;
    }
    if (normalized(a.title) === normalized(b.title)) {
        return true;
    }
    const left = words(a.title);
    const right = words(b.title);
    const shared = [...left].filter((word) => right.has(word)).length;
    const union = new Set([...left, ...right]).size;
    return union > 0 && shared / union >= 0.5;
}

export function pastFindings(findings: readonly Finding[]): PastFinding[] {
    return findings.map((finding) => ({
        id: findingId(finding),
        title: finding.title,
        path: finding.path,
        repository: finding.repository || undefined,
    }));
}

export function isPastFinding(value: unknown): value is PastFinding {
    if (!value || typeof value !== "object") {
        return false;
    }
    const item = value as Partial<PastFinding>;
    return (
        typeof item.id === "string" &&
        typeof item.title === "string" &&
        typeof item.path === "string" &&
        (item.repository === undefined || typeof item.repository === "string")
    );
}

/** For each current finding, the previous one it continues, if any. Each previous finding is used once. */
function pairs(previous: readonly PastFinding[], current: readonly Finding[]) {
    const used = new Set<number>();
    return current.map((finding) => {
        // An exact match first, so a reworded neighbour can't take its place.
        let index = previous.findIndex(
            (past, at) => !used.has(at) && past.id === findingId(finding)
        );
        if (index < 0) {
            index = previous.findIndex((past, at) => !used.has(at) && sameFinding(past, finding));
        }
        if (index < 0) {
            return undefined;
        }
        used.add(index);
        return previous[index];
    });
}

export interface Changes {
    /** Ids of the findings this check reports for the first time. */
    added: Set<string>;
    /** Findings of the previous check that this one no longer reports. */
    fixed: PastFinding[];
    /** Findings reported again. */
    kept: number;
}

/** What changed since the previous check, or nothing for a first check. */
export function changesSince(
    previous: readonly PastFinding[] | undefined,
    current: readonly Finding[]
): Changes | undefined {
    if (!previous) {
        return undefined;
    }
    const matched = pairs(previous, current);
    const continued = new Set(matched.filter(Boolean));
    return {
        added: new Set(current.filter((_, index) => !matched[index]).map(findingId)),
        fixed: previous.filter((past) => !continued.has(past)),
        kept: continued.size,
    };
}

/** The choices made on the previous check, moved to the findings this check reports again. */
export function carryTriage(
    triage: Readonly<Record<string, Triage>> | undefined,
    previous: readonly PastFinding[],
    current: readonly Finding[]
): Record<string, Triage> | undefined {
    if (!triage) {
        return undefined;
    }
    const carried: Record<string, Triage> = {};
    pairs(previous, current).forEach((past, index) => {
        const choice = past && triage[past.id];
        if (choice) {
            carried[findingId(current[index]!)] = choice;
        }
    });
    return Object.keys(carried).length ? carried : undefined;
}

/** The findings nobody has dealt with yet. */
export function openFindings(
    findings: readonly Finding[],
    triage: Readonly<Record<string, Triage>> | undefined
): Finding[] {
    return triage ? findings.filter((finding) => !triage[findingId(finding)]) : [...findings];
}

/** Keeps only valid choices from a saved report. */
export function restoreTriage(value: unknown): Record<string, Triage> | undefined {
    if (!value || typeof value !== "object" || Array.isArray(value)) {
        return undefined;
    }
    const entries = Object.entries(value).filter(([, choice]) => isTriage(choice));
    return entries.length ? (Object.fromEntries(entries) as Record<string, Triage>) : undefined;
}
