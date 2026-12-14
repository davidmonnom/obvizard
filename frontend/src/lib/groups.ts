import { draftKey, normalizePR } from "./drafts";
import type { Draft } from "./drafts";
import { draftUrls, prLabel, prNumber, repositoryOf, sourceFor } from "./pulls";
import { isActive, stages } from "./reviews";
import type { ReviewRun } from "./reviews";
import { currentStage, outcome } from "./status";

/** Shows every check, or only finished ones with a given outcome. */
export type StatusFilter = "all" | "fix" | "look" | "clear";

export const statusFilters: readonly (readonly [StatusFilter, string, string])[] = [
    ["all", "All", "Every check"],
    ["fix", "Fix", "Checks with something to fix"],
    ["look", "Look at", "Checks with something to look at"],
    ["clear", "Clear", "Nothing blocking, or everything handled"],
];

/** The filter a finished check falls under. Unfinished checks only show under "All". */
export function filterOf(run?: ReviewRun): StatusFilter | undefined {
    if (run?.status !== "done") {
        return undefined;
    }
    const { tone } = outcome(run);
    return tone === "high" ? "fix" : tone === "med" ? "look" : "clear";
}

const day = 24 * 60 * 60 * 1000;

/** Finished checks are grouped by when they ended, so a long list reads like a history. */
export function endedGroup(ended: number | undefined, now: number): string {
    const midnight = new Date(now);
    midnight.setHours(0, 0, 0, 0);
    const today = midnight.getTime();
    if (!ended) {
        return "Earlier";
    }
    if (ended >= today) {
        return "Today";
    }
    if (ended >= today - day) {
        return "Yesterday";
    }
    if (ended >= today - 6 * day) {
        return "Last 7 days";
    }
    return "Earlier";
}

const endedGroups = ["Today", "Yesterday", "Last 7 days", "Earlier"];

/** A pasted pull request link matches exactly; words match any part of a branch, link, number or title. */
export function matchesSearch(search: string, draft: Draft, run?: ReviewRun): boolean {
    const query = search.trim().toLowerCase();
    if (!query) {
        return true;
    }
    const urls = draftUrls(draft);
    const pasted = normalizePR(search.trim());
    if (pasted) {
        return urls.includes(pasted);
    }

    const haystack = urls
        .flatMap((url) => {
            const source = sourceFor(run, url);
            return [
                url,
                prLabel(url),
                repositoryOf(url),
                `#${prNumber(url)}`,
                source?.branch ?? "",
                source?.title ?? "",
            ];
        })
        .join("\n")
        .toLowerCase();
    return query.split(/\s+/).every((word) => haystack.includes(word));
}

/** How many checks matching the search fall under each filter. */
export function filterCounts(
    drafts: Draft[],
    search: string,
    runs: ReadonlyMap<string, ReviewRun>
): Record<StatusFilter, number> {
    const counts = { all: 0, fix: 0, look: 0, clear: 0 };
    for (const draft of drafts) {
        const run = runs.get(draftKey(draft));
        if (!matchesSearch(search, draft, run)) {
            continue;
        }
        counts.all++;
        const filter = filterOf(run);
        if (filter) {
            counts[filter]++;
        }
    }
    return counts;
}

export function groupDrafts(
    drafts: Draft[],
    search: string,
    runs: ReadonlyMap<string, ReviewRun>,
    filter: StatusFilter = "all",
    now = Date.now()
) {
    const runOf = (draft: Draft) => runs.get(draftKey(draft));
    const newest = drafts
        .filter((draft) => matchesSearch(search, draft, runOf(draft)))
        .filter((draft) => filter === "all" || filterOf(runOf(draft)) === filter)
        .reverse();
    // Latest result first; a check run again moves back to the top.
    const finished = newest
        .filter((draft) => runOf(draft)?.status === "done")
        .sort((a, b) => (runOf(b)?.ended ?? 0) - (runOf(a)?.ended ?? 0));
    const groups = [
        { label: "In progress", items: newest.filter((draft) => isActive(runOf(draft))) },
        ...endedGroups.map((label) => ({
            label,
            items: finished.filter((draft) => endedGroup(runOf(draft)?.ended, now) === label),
        })),
        {
            label: "Didn't finish",
            items: newest.filter((draft) => {
                const status = runOf(draft)?.status;
                return status === "error" || status === "cancelled";
            }),
        },
        { label: "Not started", items: newest.filter((draft) => !runOf(draft)) },
    ];
    return groups.filter((group) => group.items.length);
}

export function runningStep(run: ReviewRun): {
    text: string;
    count: string;
    label: string;
    width: number;
} {
    if (run.status === "stopping") {
        return { text: "Stopping…", count: "", label: "", width: 0 };
    }
    if (run.status === "queued") {
        return { text: "Waiting for a free slot", count: "", label: "", width: 0 };
    }
    const active = Math.max(currentStage(run), 0);
    return {
        text: stages[active]?.[1] ?? "Starting",
        count: `${active + 1} / ${stages.length}`,
        label: `step ${active + 1} of ${stages.length}`,
        width: ((active + 0.5) / stages.length) * 100,
    };
}
