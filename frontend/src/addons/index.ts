import type { Addon, ParsedTitle } from "./addon";
import { odoo } from "./odoo";

export type { ParsedTitle } from "./addon";

/** The repository families Obvizard knows about. Add one here to adapt it. */
const addons: readonly Addon[] = [odoo];

/** The name to show for a repository: an addon's, or the repository's own. */
export function repositoryName(owner: string, repository: string): string {
    for (const addon of addons) {
        const name = addon.repositoryName?.(owner, repository);
        if (name) {
            return name;
        }
    }
    return repository;
}

/** A title as an addon reads it, or as written. */
export function parseTitle(owner: string, repository: string, title: string): ParsedTitle {
    for (const addon of addons) {
        const parsed = addon.parseTitle?.(owner, repository, title);
        if (parsed) {
            return parsed;
        }
    }
    return { text: title };
}
