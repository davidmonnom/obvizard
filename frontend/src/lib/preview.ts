import { ReviewService } from "../../bindings/obvizard/internal/app";
import type { Draft } from "./drafts";
import { draftUrls } from "./pulls";

export async function preview(draft: Draft, signal: AbortSignal) {
    if (signal.aborted) {
        throw new DOMException("Preview cancelled", "AbortError");
    }

    const request = ReviewService.PreviewReview(draft.primary, draft.companion ?? "");
    signal.addEventListener("abort", () => void request.cancel(), { once: true });
    const { pulls, contextRepository } = await request;
    if (signal.aborted) {
        throw new DOMException("Preview cancelled", "AbortError");
    }

    const urls = draftUrls(draft);
    if (
        !pulls?.[0] ||
        pulls.length !== urls.length ||
        pulls.some((pull, i) => pull.url !== urls[i])
    ) {
        throw new Error("Couldn't confirm the repositories. Try again.");
    }
    return { pulls, context: pulls.length === 1 ? contextRepository : undefined };
}
