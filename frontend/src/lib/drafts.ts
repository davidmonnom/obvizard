/**
 * A check in the queue: one pull request, or up to maxPulls from different repositories checked
 * together. `companion` holds the related links separated by spaces (a link never contains one),
 * the way the database keeps them, so checks saved with one related link still read.
 */
export interface Draft {
    primary: string;
    companion?: string;
}

/** The most pull requests one check reads together, as the Go side allows (review.MaxPulls). */
export const maxPulls = 5;

/** Identifies a check, in the queue and in saved reports. */
export function draftKey(draft: Draft): string {
    return JSON.stringify([draft.primary, draft.companion ?? ""]);
}

/** The related links of a check, without the primary one. */
export function relatedUrls(draft: Draft): string[] {
    return draft.companion ? draft.companion.split(" ") : [];
}

/** A check from its links, the primary one first. */
export function makeDraft(primary: string, related: readonly string[] = []): Draft {
    return related.length ? { primary, companion: related.join(" ") } : { primary };
}

/** The canonical link of a GitHub pull request, or undefined. Accepts links to its Files, Commits and Checks tabs. */
export function normalizePR(raw: string): string | undefined {
    try {
        const url = new URL(raw);
        if (url.origin !== "https://github.com" || url.username || url.password) {
            return;
        }
        // Links copied from a pull request's Files, Commits or Checks tab point to the same pull request.
        const match = url.pathname.match(
            /^\/(?<owner>[\w.-]+)\/(?<repo>[\w.-]+)\/pull\/(?<number>[1-9]\d*)(?:\/(?:files|commits|checks)(?:\/.*)?)?\/?$/
        );
        const { owner, repo, number } = match?.groups ?? {};
        if (owner && repo && number) {
            return `https://github.com/${owner.toLowerCase()}/${repo.toLowerCase()}/pull/${number}`;
        }
    } catch {
        return;
    }
    return undefined;
}

/** Read drafts saved by any version, dropping what isn't valid. */
export function restoreDrafts(stored: unknown): Draft[] {
    if (!Array.isArray(stored)) {
        return [];
    }

    return stored.flatMap((entry): Draft[] => {
        if (typeof entry === "string" && normalizePR(entry) === entry) {
            return [{ primary: entry }];
        }
        if (
            !entry ||
            typeof entry !== "object" ||
            typeof entry.primary !== "string" ||
            normalizePR(entry.primary) !== entry.primary
        ) {
            return [];
        }
        const primary: string = entry.primary;
        const related =
            typeof entry.companion === "string" && entry.companion
                ? entry.companion.split(" ")
                : [];
        const links = [primary, ...related];
        const valid =
            links.length <= maxPulls &&
            new Set(links).size === links.length &&
            related.every((url: string) => normalizePR(url) === url);
        return [makeDraft(primary, valid ? related : [])];
    });
}

/** The folder a pull request's code goes in: named after its repository. */
function folderOf(url: string): string {
    return new URL(url).pathname.split("/")[2]!;
}

/**
 * The queue with a new check. A check that adds related pull requests absorbs the separate checks
 * of those pull requests, and a combined check it extends. Throws with a message for the user.
 */
export function addDraft(
    drafts: Draft[],
    primary: string,
    related: readonly string[] = []
): Draft[] {
    const links = [primary, ...related];
    if (new Set(links).size !== links.length) {
        throw new Error("Each pull request can only be added once.");
    }
    if (links.length > maxPulls) {
        throw new Error(`A check can read at most ${maxPulls} pull requests together.`);
    }
    // Each repository's code goes in its own folder, named after the repository.
    if (new Set(links.map(folderOf)).size !== links.length) {
        throw new Error("Choose pull requests from different repositories.");
    }

    const requested = new Set(links);
    const matching = drafts.filter((draft) =>
        [draft.primary, ...relatedUrls(draft)].some((url) => requested.has(url))
    );
    // A combined check can only grow into this one: taking part of it would leave the rest behind.
    if (
        matching.some(
            (draft) =>
                relatedUrls(draft).length &&
                ![draft.primary, ...relatedUrls(draft)].every((url) => requested.has(url))
        )
    ) {
        throw new Error(
            "One of these pull requests is already checked together with others. Check them separately first."
        );
    }
    if (!related.length && matching.length > 0) {
        throw new Error("This pull request is already in the queue.");
    }

    const draft = makeDraft(primary, related);
    if (matching.length === 0) {
        return [...drafts, draft];
    }

    // Replace the first matching draft in place and absorb the others.
    return drafts.flatMap((item) => {
        if (item === matching[0]) {
            return [draft];
        }
        return matching.includes(item) ? [] : [item];
    });
}
