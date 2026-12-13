import { StorageService } from "../../bindings/obvizard/internal/app";

/** The preferences saved in the database. */
export const Preference = {
    appearance: "obvizard.appearance",
    accent: "obvizard.accent",
    effort: "obvizard.effort",
    workspace: "obvizard.workspace",
    claudeUsage: "obvizard.claudeUsage",
    sidebarWidth: "obvizard.sidebarWidth",
} as const;
export type PreferenceKey = (typeof Preference)[keyof typeof Preference];

const writes = new Map<PreferenceKey, Promise<void>>();

export function parseStored<T>(value: string | null | undefined, fallback: T): T {
    try {
        return value == null ? fallback : (JSON.parse(value) as T);
    } catch {
        return fallback;
    }
}

/** Save a preference. Writes to the same key happen in order. */
export function savePreference(key: PreferenceKey, value: string): Promise<void> {
    const write = (writes.get(key) ?? Promise.resolve())
        .catch(() => undefined)
        .then(() => StorageService.SavePreference(key, value));
    writes.set(key, write);
    return write;
}
