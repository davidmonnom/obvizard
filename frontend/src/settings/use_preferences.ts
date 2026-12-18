import { useLayoutEffect, useRef, useState } from "react";
import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { Kind } from "../../bindings/obvizard/internal/agent";
import {
    type Limits,
    WorkspaceService,
    type WorkspaceConfig,
} from "../../bindings/obvizard/internal/app";
import { type Assistant, isAssistant } from "../lib/assistant";
import { initialEffort, type Level } from "../lib/effort";
import { type Accent, accentFrom, isMode, type Mode, rememberEarly } from "../lib/palettes";
import { parseStored, Preference, savePreference } from "../lib/storage";

export type Field = "instructions" | "skills" | "localClones" | Assistant;
type Config = WorkspaceConfig & { agent: Assistant };
function restore(saved?: string): Config {
    const value = parseStored<Partial<WorkspaceConfig> | null>(saved, null);
    const path = (key: Field) => (typeof value?.[key] === "string" ? value[key].trim() : "");
    return {
        agent: isAssistant(value?.agent) ? value.agent : Kind.KindClaude,
        instructions: path("instructions"),
        skills: path("skills"),
        localClones: path("localClones"),
        claude: path(Kind.KindClaude),
        codex: path(Kind.KindCodex),
        preselectContext: value?.preselectContext === true,
        preselectDiscussion: value?.preselectDiscussion === true,
        preselectCI: value?.preselectCI === true,
    };
}

/** What the person chose in Settings, checked and saved as it changes. */
export function usePreferencesState(
    saved: Partial<Record<string, string>>,
    warn: (text: string) => void,
    limits: Limits
) {
    const [config, setConfig] = useState(() => restore(saved[Preference.PreferenceWorkspace]));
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
        mutationFn: (next: Config) =>
            savePreference(Preference.PreferenceWorkspace, JSON.stringify(next)),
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
            // The skills and the local clones are folders; the guidelines and the programs are files.
            const path = await WorkspaceService.ChoosePath(
                field === "skills" || field === "localClones"
            );
            if (path) {
                update({ [field]: path }, field);
            }
        },
    });
    const [effort, setEffort] = useState(() => initialEffort(saved[Preference.PreferenceEffort]));

    function changeEffort(level: Level) {
        setEffort(level);
        void savePreference(Preference.PreferenceEffort, level).catch(() =>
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
        showResult: (field: Field) =>
            Boolean(saved[Preference.PreferenceWorkspace] || touched[field]),
        /** Whether this field changed and its new result is still on the way. */
        rechecking: (field: Field) => check.isPlaceholderData && changed === field,
        setAgent: (agent: Assistant) => update({ agent }, agent),
        ...useAppearance(saved),
        sidebar: useSidebarLayout(saved, limits),
    };
}

/** The sidebar opens 288px wide and the arrow keys move its edge by 16px. */
export const sidebarWidths = { initial: 288, step: 16 };

/** How narrow and how wide the sidebar can be: Go says, as it checks the saved width. */
type WidthLimits = Pick<Limits, "minSidebarWidth" | "maxSidebarWidth">;

export function clampWidth(width: number, limits: WidthLimits) {
    return Math.round(Math.min(limits.maxSidebarWidth, Math.max(limits.minSidebarWidth, width)));
}

function useSidebarLayout(saved: Partial<Record<string, string>>, limits: WidthLimits) {
    const [width, setWidth] = useState(() =>
        clampWidth(
            Number(saved[Preference.PreferenceSidebarWidth]) || sidebarWidths.initial,
            limits
        )
    );
    return {
        width,
        /** Keeps a new width; a drag only calls this once the pointer is released. */
        resize: (value: number) => {
            const next = clampWidth(value, limits);
            if (next === width) {
                return;
            }
            setWidth(next);
            void savePreference(Preference.PreferenceSidebarWidth, String(next)).catch(
                () => undefined
            );
        },
    };
}

/** Two independent settings: the mode (light, dark or following the system) and the accent colour. */
function useAppearance(saved: Partial<Record<string, string>>) {
    const stored = saved[Preference.PreferenceAppearance];
    const [mode, setMode] = useState<Mode>(isMode(stored) ? stored : "system");
    const storedAccent = saved[Preference.PreferenceAccent];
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
            void savePreference(Preference.PreferenceAppearance, value).catch(() => undefined);
        },
        changeAccent: (value: Accent) => {
            setAccent(value);
            void savePreference(Preference.PreferenceAccent, value).catch(() => undefined);
        },
    };
}
