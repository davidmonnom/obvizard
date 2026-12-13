import type { Addon, ParsedTitle } from "./addon";

/** Odoo Community (odoo/odoo) and Odoo Enterprise (odoo/enterprise). */

const names: Record<string, string> = { odoo: "Community", enterprise: "Enterprise" };

const titleTags: Record<string, string> = {
    FIX: "Fix",
    IMP: "Improvement",
    ADD: "New",
    REF: "Refactor",
    REM: "Removal",
    REV: "Revert",
    MOV: "Move",
    PERF: "Performance",
    I18N: "Translations",
    MERGE: "Merge",
    FW: "Forward port",
    CLA: "Contributor agreement",
};

/** Any repository of the odoo organisation follows its commit guidelines. */
function isOdoo(owner: string): boolean {
    return owner === "odoo";
}

export const odoo: Addon = {
    repositoryName(owner, repository) {
        return isOdoo(owner) ? names[repository] : undefined;
    },

    /** Odoo titles read "[FIX] stock, mrp: keep the lot". */
    parseTitle(owner, _repository, title): ParsedTitle | undefined {
        if (!isOdoo(owner)) {
            return undefined;
        }
        const match = title.match(/^\s*\[([A-Za-z0-9]+)\]\s*(?:([^:]{1,120}):\s*)?(.+)$/);
        if (!match) {
            return undefined;
        }
        const [, tag = "", modules, rest = ""] = match;
        const text = rest.trim();
        return {
            text: text.charAt(0).toUpperCase() + text.slice(1),
            tag: titleTags[tag.toUpperCase()] ?? tag.toUpperCase(),
            modules: modules?.trim(),
        };
    },
};
