import { draftKey, normalizePR } from "./drafts";
import type { Draft } from "./drafts";
import { draftUrls, prLabel, prNumber, repositoryOf, sourceFor } from "./pulls";
import { isActive, stages } from "./reviews";
import type { ReviewRun } from "./reviews";
import { currentStage } from "./status";

const groups: readonly [string, (run?: ReviewRun) => boolean][] = [
    ["In progress", (run) => isActive(run)],
    ["Ready for you", (run) => run?.status === "done"],
    ["Didn't finish", (run) => run?.status === "error" || run?.status === "cancelled"],
    ["Not started", (run) => !run],
];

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

export function groupDrafts(drafts: Draft[], search: string, runs: ReadonlyMap<string, ReviewRun>) {
    const newest = drafts
        .filter((draft) => matchesSearch(search, draft, runs.get(draftKey(draft))))
        .reverse();
    return groups
        .map(([label, matches]) => ({
            label,
            items: newest.filter((draft) => matches(runs.get(draftKey(draft)))),
        }))
        .filter((group) => group.items.length);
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
