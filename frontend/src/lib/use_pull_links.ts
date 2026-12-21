import { useQueries } from "@tanstack/react-query";
import { ReviewService } from "../../bindings/obvizard/internal/app";
import type { Link } from "../../bindings/obvizard/internal/addons";
import { normalizePR, type Draft } from "./drafts";
import { draftUrls, pullLinks } from "./pulls";
import type { ReviewRun } from "./reviews";

/** A commit message can be amended: read the links again after ten minutes. */
const linksLifetime = 10 * 60 * 1000;

/**
 * The pages about the pull requests of a check outside GitHub, such as their builds and their
 * task. They are read from GitHub as soon as the check is open, so they show before it starts;
 * those of its report stand in for a pull request GitHub couldn't answer for.
 */
export function usePullLinks(draft: Draft, run?: ReviewRun): Link[] {
    const urls = draftUrls(draft);
    const results = useQueries({
        queries: urls.map((url) => ({
            queryKey: ["pullLinks", url],
            queryFn: async ({ signal }: { signal: AbortSignal }) => {
                const request = ReviewService.PullLinks(url);
                signal.addEventListener("abort", () => void request.cancel(), { once: true });
                return (await request) ?? [];
            },
            staleTime: linksLifetime,
            gcTime: linksLifetime,
            retry: 1,
        })),
    });
    // Links on their way hold back the report's, which may be older: those stand in only for a
    // pull request GitHub couldn't answer for.
    const fetched: Record<string, Link[]> = {};
    urls.forEach((url, i) => {
        const result = results[i];
        if (result?.data || result?.isPending) {
            fetched[normalizePR(url) ?? url] = result.data ?? [];
        }
    });
    return pullLinks(run, fetched);
}
