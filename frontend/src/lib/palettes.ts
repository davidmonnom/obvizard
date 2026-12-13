/**
 * The accent colours. Each one only drives the accent (buttons, selection, focus, links, progress
 * and the wizard's hat); severity colours never change. The CSS holds every token of each palette
 * (public/style.css, "Accent palettes"); here are only what Settings shows on its tiles.
 */
export const palettes = [
    {
        id: "arcane",
        name: "Arcane",
        light: "#7C3FD0",
        dark: "#B784F0",
        hat: "#B784F0",
        edge: "#7C3FD0",
    },
    {
        id: "midnight",
        name: "Midnight",
        light: "#4F46E5",
        dark: "#A5B4FC",
        hat: "#8D87EE",
        edge: "#4F46E5",
    },
    {
        id: "ocean",
        name: "Ocean",
        light: "#0369A1",
        dark: "#7DD3FC",
        hat: "#5B9EC2",
        edge: "#0369A1",
    },
    {
        id: "lagoon",
        name: "Lagoon",
        light: "#0F766E",
        dark: "#5EEAD4",
        hat: "#63A6A1",
        edge: "#0F766E",
    },
    {
        id: "fuchsia",
        name: "Fuchsia",
        light: "#A21CAF",
        dark: "#F0ABFC",
        hat: "#C36BCB",
        edge: "#A21CAF",
    },
    {
        id: "rose",
        name: "Rose",
        light: "#BE123C",
        dark: "#FDA4AF",
        hat: "#D56580",
        edge: "#BE123C",
    },
    {
        id: "mocha",
        name: "Mocha",
        light: "#8B5A2B",
        dark: "#E7C9A9",
        hat: "#B49475",
        edge: "#8B5A2B",
    },
    {
        id: "graphite",
        name: "Graphite",
        light: "#1F2937",
        dark: "#E5E7EB",
        hat: "#9CA3AF",
        edge: "#374151",
    },
] as const;

export type Accent = (typeof palettes)[number]["id"];
export type Mode = "light" | "dark" | "system";

export const defaultAccent: Accent = "arcane";

export function isAccent(value: unknown): value is Accent {
    return palettes.some((palette) => palette.id === value);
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
