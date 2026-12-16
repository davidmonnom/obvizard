import { Accent as AccentName } from "../../bindings/obvizard/internal/storage";

/** An accent colour, as Go names them (storage.Accent). */
export type Accent = Exclude<AccentName, AccentName.$zero>;

interface Palette {
    id: Accent;
    name: string;
    light: string;
    dark: string;
    hat: string;
    edge: string;
}

/**
 * The accent colours. Each one only drives the accent (buttons, selection, focus, links, progress
 * and the wizard's hat); severity colours never change. None sits near red, amber or green, which
 * mean "to fix", "to look at" and "nothing blocking": an accent must never read as a status. The CSS holds every token of each palette
 * (styles/theme.css, "Accent palettes"). Settings uses these values for its tiles.
 */
export const palettes = [
    {
        id: AccentName.AccentGold,
        name: "Gold",
        light: "#F2B124",
        dark: "#FFD66B",
        hat: "#E6AC31",
        edge: "#956400",
    },
    {
        id: AccentName.AccentArcane,
        name: "Arcane",
        light: "#7C3FD0",
        dark: "#B784F0",
        hat: "#B784F0",
        edge: "#7C3FD0",
    },
    {
        id: AccentName.AccentMidnight,
        name: "Midnight",
        light: "#4F46E5",
        dark: "#A5B4FC",
        hat: "#8D87EE",
        edge: "#4F46E5",
    },
    {
        id: AccentName.AccentOcean,
        name: "Ocean",
        light: "#0369A1",
        dark: "#7DD3FC",
        hat: "#5B9EC2",
        edge: "#0369A1",
    },
    {
        id: AccentName.AccentFuchsia,
        name: "Fuchsia",
        light: "#A21CAF",
        dark: "#F0ABFC",
        hat: "#C36BCB",
        edge: "#A21CAF",
    },
    {
        id: AccentName.AccentGraphite,
        name: "Graphite",
        light: "#1F2937",
        dark: "#E5E7EB",
        hat: "#9CA3AF",
        edge: "#374151",
    },
] as const satisfies readonly Palette[];

/** Fails to compile when Go names an accent that has no palette here. */
type Missing = Exclude<Accent, (typeof palettes)[number]["id"]>;
export const everyAccentHasAPalette: [Missing] extends [never] ? true : never = true;

export type Mode = "light" | "dark" | "system";

export const defaultAccent: Accent = AccentName.AccentGold;

export function isAccent(value: unknown): value is Accent {
    return palettes.some((palette) => palette.id === value);
}

/** Palettes removed because they sat next to a severity colour, and the closest one left. */
const retiredAccents: Record<string, Accent> = {
    lagoon: AccentName.AccentOcean,
    rose: AccentName.AccentFuchsia,
    mocha: AccentName.AccentGold,
};

/** The accent to use for a saved value: retired palettes move to their closest successor. */
export function accentFrom(value: unknown): Accent {
    if (isAccent(value)) {
        return value;
    }
    return (typeof value === "string" && retiredAccents[value]) || defaultAccent;
}

export function isMode(value: unknown): value is Mode {
    return value === "light" || value === "dark" || value === "system";
}

/**
 * The mode and accent are also kept in localStorage, which the page reads synchronously before
 * its first paint (index.html), so the app never flashes the wrong colours while it loads.
 * The database stays the reference: this copy is rewritten from it on every start.
 */
export const earlyKeys = { mode: "obvizard.mode", accent: "obvizard.accent" } as const;

export function rememberEarly(mode: Mode, accent: Accent) {
    try {
        localStorage.setItem(earlyKeys.mode, mode);
        localStorage.setItem(earlyKeys.accent, accent);
    } catch {
        // Without storage, the colours are applied once the preferences load.
    }
}
