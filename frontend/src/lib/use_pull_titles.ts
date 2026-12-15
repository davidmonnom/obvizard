import { useQueries } from "@tanstack/react-query";
import { ReviewService } from "../../bindings/obvizard/internal/app";
import type { Draft } from "./drafts";
import { draftUrls, titleFor } from "./pulls";
import type { FetchedTitles } from "./pulls";
import type { ReviewRun } from "./reviews";

/** A title rarely changes: read it again at most once an hour. */
const titleLifetime = 60 * 60 * 1000;

/**
 * Reads from GitHub the titles a check doesn't know yet, so a pull request added to the queue is
 * named before its check starts. `loading` is true while a missing title is on its way.
 */
export function usePullTitles(draft: Draft, run?: ReviewRun) {
    const missing = draftUrls(draft).filter((url) => !titleFor(run, url));
    const results = useQueries({
        queries: missing.map((url) => ({
            queryKey: ["pullTitle", url],
            queryFn: async ({ signal }: { signal: AbortSignal }) => {
                const request = ReviewService.PullTitle(url);
                signal.addEventListener("abort", () => void request.cancel(), { once: true });
                return await request;
            },
            staleTime: titleLifetime,
            gcTime: titleLifetime,
            retry: 1,
        })),
    });
    const fetched: FetchedTitles = {};
    missing.forEach((url, i) => {
        const title = results[i]?.data;
        if (title) {
            fetched[url] = title;
        }
    });
    // Only the first pull request with a title names the check: wait for it alone.
    const loading = Boolean(missing.length) && Boolean(results[0]?.isPending);
    return { fetched, loading };
}
