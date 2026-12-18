import { Browser } from "@wailsio/runtime";
import type { Link } from "../../bindings/obvizard/internal/addons";
import type { Finding, Source } from "../../bindings/obvizard/internal/review";
import { parseTitle, repositoryName } from "../addons";
import type { ParsedTitle } from "../addons";
import { normalizePR, relatedUrls } from "./drafts";
import type { Draft } from "./drafts";
import type { ReviewRun } from "./reviews";

/** How people name pull requests in Obvizard. */

export function prParts(url: string) {
    const [, owner = "", repository = "", , number = ""] = new URL(url).pathname.split("/");
    return { owner, repository, number };
}

export function prNumber(url: string): string {
    return prParts(url).number;
}

/** "fluvy #337", or the name an addon gives the repository. */
export function prLabel(url: string): string {
    const { owner, repository, number } = prParts(url);
    return `${repositoryName(owner, repository)} #${number}`;
}

export function draftUrls(draft: Draft): string[] {
    return [draft.primary, ...relatedUrls(draft)];
}

/** "app #1", "app #1 and plugins #2", or "app #1, plugins #2 and themes #3". */
export function pairLabel(draft: Draft): string {
    const labels = draftUrls(draft).map(prLabel);
    return labels.length > 1
        ? `${labels.slice(0, -1).join(", ")} and ${labels.at(-1)}`
        : labels[0]!;
}

/** "acme/app" for one pull request, "app + plugins" for several, as GitHub names them. */
export function draftRepositories(draft: Draft): string {
    const urls = draftUrls(draft);
    if (urls.length === 1) {
        const { owner, repository } = prParts(urls[0]!);
        return `${owner}/${repository}`;
    }
    return urls.map((url) => prParts(url).repository).join(" + ");
}

/** "owner/repository" of a pull request link. */
export function repositoryOf(url: string): string {
    const { owner, repository } = prParts(url);
    return `${owner}/${repository}`;
}

export function sourceFor(run: ReviewRun | undefined, url: string): Source | undefined {
    return run?.report?.sources?.find((item) => item.pullUrl === url);
}

/** Pull request titles by URL, read from GitHub before any check (see use_pull_titles.ts). */
export type FetchedTitles = Partial<Record<string, string>>;

/**
 * A pull request's title: from the report, while the check runs from its approval, and before
 * any check from GitHub.
 */
export function titleFor(
    run: ReviewRun | undefined,
    url: string,
    fetched?: FetchedTitles
): string | undefined {
    return sourceFor(run, url)?.title || run?.titles?.[url] || fetched?.[url];
}

/** The pull request title as written on GitHub, once a check has read it. */
export function rawTitle(
    draft: Draft,
    run?: ReviewRun,
    fetched?: FetchedTitles
): string | undefined {
    return draftUrls(draft)
        .map((url) => titleFor(run, url, fetched))
        .find(Boolean);
}

/** The title of the pull request, read in its repository's convention. */
export function draftParsedTitle(
    draft: Draft,
    run?: ReviewRun,
    fetched?: FetchedTitles
): { raw: string; parsed: ParsedTitle } | undefined {
    for (const url of draftUrls(draft)) {
        const raw = titleFor(run, url, fetched);
        if (!raw) {
            continue;
        }
        const { owner, repository } = prParts(url);
        return { raw, parsed: parseTitle(owner, repository, raw) };
    }
    return undefined;
}

/** A title of a repository given as "owner/repository", read in its convention. */
export function repositoryTitle(fullName: string, title: string): string {
    const [owner = "", repository = ""] = fullName.split("/");
    return parseTitle(owner, repository, title).text;
}

export function draftTitle(
    draft: Draft,
    run?: ReviewRun,
    fetched?: FetchedTitles
): string | undefined {
    return draftParsedTitle(draft, run, fetched)?.parsed.text;
}

/** Reports often quote full GitHub links; show them the way the rest of Obvizard names pull requests. */
export function readableLinks(text: string): string {
    // A Markdown link keeps its target: only the text people read is shortened.
    return text.replace(/(?<!\]\()https:\/\/github\.com\/[\w.-]+\/[\w.-]+\/pull\/\d+/g, (url) =>
        prLabel(url)
    );
}

/**
 * The pages an addon links the pull requests of a check to, such as their builds and their task,
 * each once, by address and by label: two "Runbot" would look the same. Those read from GitHub, by
 * pull request, replace the ones its report holds for it, also while they are on their way (an
 * empty list): the report's stand in only for a pull request GitHub couldn't answer for.
 */
export function pullLinks(
    run: ReviewRun | undefined,
    fetched: Readonly<Record<string, Link[]>> = {}
): Link[] {
    const links: Link[] = [];
    const reported = (run?.report?.sources ?? [])
        .filter((source) => {
            const pr = normalizePR(source.pullUrl ?? "");
            return !pr || !Object.hasOwn(fetched, pr);
        })
        .flatMap((source) => source.links ?? []);
    for (const link of [...Object.values(fetched).flat(), ...reported]) {
        const seen = links.some((other) => other.url === link.url || other.label === link.label);
        if (link.url.startsWith("https://") && !seen) {
            links.push(link);
        }
    }
    return links;
}

/** Where a finding opens on GitHub: its own line, when Go linked it, else its pull request. */
export function findingLink(finding: Finding): { url: string; label: string } {
    const inDiff = finding.inDiff || !finding.kind;
    // Go builds the link; only a GitHub page is ever opened from a report.
    if (finding.url?.startsWith("https://github.com/")) {
        return {
            url: finding.url,
            label: inDiff ? "Open this line on GitHub" : "Open this file on GitHub",
        };
    }
    const pr = normalizePR(finding.pullRequest) ?? "";
    return inDiff
        ? { url: pr && `${pr}/files`, label: "Open on GitHub" }
        : { url: pr, label: "Open the pull request" };
}

export function openFinding(finding: Finding) {
    const { url } = findingLink(finding);
    if (url) {
        void Browser.OpenURL(url);
    }
}

export function openGitHub(url: string, files = false) {
    const pr = normalizePR(url);
    if (pr) {
        void Browser.OpenURL(files ? `${pr}/files` : pr);
    }
}
