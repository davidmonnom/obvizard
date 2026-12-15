import { useLayoutEffect, useRef, useState } from "react";
import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { WorkspaceService, type WorkspaceConfig } from "../../bindings/obvizard/internal/app";
import { type Assistant, isAssistant } from "../lib/assistant";
import { initialEffort, type Level } from "../lib/effort";
import { type Accent, accentFrom, isMode, type Mode, rememberEarly } from "../lib/palettes";
import { parseStored, Preference, savePreference } from "../lib/storage";

export type Field = "instructions" | Assistant;
type Config = WorkspaceConfig & { agent: Assistant };
function restore(saved?: string): Config {
    const value = parseStored<Partial<WorkspaceConfig> | null>(saved, null);
    const path = (key: Field) => (typeof value?.[key] === "string" ? value[key].trim() : "");
    return {
        agent: isAssistant(value?.agent) ? value.agent : Kind.KindClaude,
        instructions: path("instructions"),
        claude: path(Kind.KindClaude),
        codex: path(Kind.KindCodex),
        preselectContext: value?.preselectContext === true,
    };
}

export function usePreferences(
    saved: Partial<Record<string, string>>,
    warn: (text: string) => void
) {
    const [config, setConfig] = useState(() => restore(saved[Preference.workspace]));
    const [missing, setMissing] = useState(false);
    const [touched, setTouched] = useState<Partial<Record<Field, boolean>>>({});
    // The path changed last, if any. A new check keeps showing the last report, so a toggle doesn't
    // blank every status line and shift the page; only the field that changed waits for its result.
    const [changed, setChanged] = useState<Field>();
    const check = useQuery({
        queryKey: ["workspace", config],
        queryFn: () => WorkspaceService.CheckWorkspace(config),
        placeholderData: keepPreviousData,
    });
    const save = useMutation({
        mutationFn: (next: Config) => savePreference(Preference.workspace, JSON.stringify(next)),
    });

    function update(patch: Partial<Config>, field?: Field) {
        const next = { ...config, ...patch };
        setMissing(false);
        setChanged(field);
        if (field) {
            setTouched((previous) => ({ ...previous, [field]: true }));
        }
        setConfig(next);
        save.mutate(next);
    }
    const choose = useMutation({
        mutationFn: async (field: Field) => {
            const path = await WorkspaceService.ChoosePath(false);
            if (path) {
                update({ [field]: path }, field);
            }
        },
    });
    const [effort, setEffort] = useState(() => initialEffort(saved[Preference.effort]));

    function changeEffort(level: Level) {
        setEffort(level);
        void savePreference(Preference.effort, level).catch(() =>
            warn("Obvizard couldn't remember this choice for next time.")
        );
    }
    return {
        config,
        report: check.data,
        check,
        save,
        update,
        choose,
        missing,
        setMissing,
        effort,
        changeEffort,
        showResult: (field: Field) => Boolean(saved[Preference.workspace] || touched[field]),
        /** Whether this field changed and its new result is still on the way. */
        rechecking: (field: Field) => check.isPlaceholderData && changed === field,
        setAgent: (agent: Assistant) => update({ agent }, agent),
        ...useAppearance(saved),
        sidebar: useSidebarLayout(saved),
    };
}

/** The sidebar is 240 to 400px wide, kept like the theme. */
export const sidebarWidths = { min: 240, max: 400, initial: 288, step: 16 };

export function clampWidth(width: number) {
    return Math.round(Math.min(sidebarWidths.max, Math.max(sidebarWidths.min, width)));
}

function useSidebarLayout(saved: Partial<Record<string, string>>) {
    const [width, setWidth] = useState(() =>
        clampWidth(Number(saved[Preference.sidebarWidth]) || sidebarWidths.initial)
    );
    return {
        width,
        /** Keeps a new width; a drag only calls this once the pointer is released. */
        resize: (value: number) => {
            const next = clampWidth(value);
            if (next === width) {
                return;
            }
            setWidth(next);
            void savePreference(Preference.sidebarWidth, String(next)).catch(() => undefined);
        },
    };
}

/** Two independent settings: the mode (light, dark or following the system) and the accent colour. */
function useAppearance(saved: Partial<Record<string, string>>) {
    const stored = saved[Preference.appearance];
    const [mode, setMode] = useState<Mode>(isMode(stored) ? stored : "system");
    const storedAccent = saved[Preference.accent];
    const [accent, setAccent] = useState<Accent>(accentFrom(storedAccent));
    const [dark, setDark] = useState(() => matchMedia("(prefers-color-scheme: dark)").matches);
    const theme = mode === "system" ? (dark ? "dark" : "light") : mode;
    const previousTheme = useRef(theme);

    useLayoutEffect(() => {
        const media = matchMedia("(prefers-color-scheme: dark)");
        const sync = () => setDark(media.matches);
        media.addEventListener("change", sync);
        return () => media.removeEventListener("change", sync);
    }, []);

    useLayoutEffect(() => {
        const root = document.documentElement;
        root.dataset.theme = theme;
        // Only animate a change of theme, never the initial preference load.
        if (previousTheme.current === theme) {
            return;
        }
        previousTheme.current = theme;
        root.classList.add("theme-changing");
        const clear = () => root.classList.remove("theme-changing");
        const timer = window.setTimeout(clear, 300);
        return () => {
            window.clearTimeout(timer);
            clear();
        };
    }, [theme]);

    useLayoutEffect(() => {
        document.documentElement.dataset.accent = accent;
        rememberEarly(mode, accent);
    }, [mode, accent]);
    return {
        theme,
        mode,
        accent,
        changeTheme: (value: Mode) => {
            setMode(value);
            void savePreference(Preference.appearance, value).catch(() => undefined);
        },
        changeAccent: (value: Accent) => {
            setAccent(value);
            void savePreference(Preference.accent, value).catch(() => undefined);
        },
    };
}
