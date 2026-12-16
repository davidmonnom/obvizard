import { StorageService } from "../../bindings/obvizard/internal/app";
import { Preference } from "../../bindings/obvizard/internal/storage";

/** The preferences saved in the database: Go names them (storage.Preference). */
export { Preference };

const writes = new Map<Preference, Promise<void>>();

export function parseStored<T>(value: string | null | undefined, fallback: T): T {
    try {
        return value == null ? fallback : (JSON.parse(value) as T);
    } catch {
        return fallback;
    }
}

/** Save a preference. Writes to the same key happen in order. */
export function savePreference(key: Preference, value: string): Promise<void> {
    const write = (writes.get(key) ?? Promise.resolve())
        .catch(() => undefined)
        .then(() => StorageService.SavePreference(key, value));
    writes.set(key, write);
    return write;
}
