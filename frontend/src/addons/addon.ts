/**
 * How a family of repositories adapts the way Obvizard shows its pull requests.
 * The rest of the interface treats every repository the same way; an addon
 * answers only for the repositories it recognises and returns undefined otherwise.
 */

/** A pull request title split into a readable sentence, a kind and the parts it touches. */
export interface ParsedTitle {
    text: string;
    tag?: string;
    modules?: string;
}

export interface Addon {
    /** A friendlier name for a repository than its GitHub name. */
    repositoryName?(owner: string, repository: string): string | undefined;
    /** Reads a title written in the repository's own convention. */
    parseTitle?(owner: string, repository: string, title: string): ParsedTitle | undefined;
}
