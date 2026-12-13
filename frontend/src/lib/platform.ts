/**
 * Obvizard runs on macOS and Linux. Shortcuts use ⌘ on macOS and Ctrl on Linux
 * (both keys work everywhere, see app.ts); this only changes how they are written.
 */
export const isMac = /Mac/.test(navigator.userAgent);

const keys = { Enter: isMac ? "↵" : "Enter", Comma: "," } as const;

/** A shortcut with the platform's modifier: shortcut("N") is "⌘N" on macOS, "Ctrl+N" on Linux. */
export function shortcut(key: string): string {
    const name = keys[key as keyof typeof keys] ?? key;
    return isMac ? "⌘" + name : "Ctrl+" + name;
}

/** The same shortcut for aria-keyshortcuts: "Meta+N" on macOS, "Control+N" on Linux. */
export function ariaShortcut(key: string): string {
    return (isMac ? "Meta+" : "Control+") + key;
}
