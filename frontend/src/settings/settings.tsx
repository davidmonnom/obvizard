import { type ReactNode, useEffect, useState } from "react";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { useLimits, usePreferences, useShell } from "../app";
import { assistantName, sharingReminder } from "../lib/assistant";
import { effortName, levels } from "../lib/effort";
import { type Mode, palettes } from "../lib/palettes";
import { Icon } from "../ui/icon";
import { Switch } from "../ui/switch";
import { Wizard } from "../ui/wizard";
import { About } from "./about";
import { Cache } from "./cache";
import type { Field } from "./use_preferences";

/**
 * One setting per line: its name on the left and the control on the right, like the system's own
 * settings, so a short page needs no heading per control. Stacked when the card is narrow.
 */
function SettingRow({
    id,
    label,
    hint,
    children,
}: {
    id: string;
    label: string;
    hint?: string;
    children: ReactNode;
}) {
    return (
        <div
            className="setting-row"
            role="radiogroup"
            aria-labelledby={id + "-label"}
            aria-describedby={hint ? id + "-hint" : undefined}
        >
            <span className="setting-label">
                <span id={id + "-label"}>{label}</span>
                {hint && (
                    <span className="field-hint" id={id + "-hint"}>
                        {hint}
                    </span>
                )}
            </span>
            <div className="setting-control">{children}</div>
        </div>
    );
}

/** What each path setting is called, holds and says, so one field draws them all. */
const pathFields: Record<
    Field,
    { label: string; placeholder: string; folder?: boolean; choose?: string; hint?: string }
> = {
    instructions: {
        label: "Guidelines file",
        placeholder: "A Markdown file",
        choose: "the guidelines file",
    },
    skills: {
        label: "Skills folder",
        placeholder: "Optional",
        folder: true,
        choose: "the skills folder",
        hint:
            "Each folder with a SKILL.md is a skill, linked folders included. A check reads them all, " +
            "unless you tick some when you start it. Only documents and data, such as .jsonl, are " +
            "copied for it: the assistant searches the data instead of running a skill's scripts, " +
            "which are never copied or run.",
    },
    localClones: {
        label: "Local clones folder",
        placeholder: "Optional, such as ~/workspace",
        folder: true,
        choose: "the local clones folder",
        hint:
            "A folder with your own clones, such as community and enterprise. The first check of one " +
            "of their repositories copies its history from there instead of downloading it: only " +
            "newer commits come from GitHub. Your branches are never copied, and your clones are " +
            "never changed.",
    },
    [Kind.KindClaude]: {
        label: assistantName(Kind.KindClaude) + " program",
        placeholder: "Found automatically",
    },
    [Kind.KindCodex]: {
        label: assistantName(Kind.KindCodex) + " program",
        placeholder: "Found automatically",
    },
};

function PathField({ field }: { field: Field }) {
    const preferences = usePreferences();
    const { config, report, choose, update, check, showResult, rechecking } = preferences;
    const [editing, setEditing] = useState(false);
    const { label, placeholder, folder, hint } = pathFields[field];
    const program = field === Kind.KindClaude || field === Kind.KindCodex;
    const waiting = rechecking(field) || (check.isFetching && !report);
    const result = !editing && showResult(field) && !waiting ? report?.[field] : undefined;
    const choosing = choose.variables === field;
    const pending = !editing && waiting && showResult(field);
    const error =
        choosing && choose.isError
            ? folder
                ? "Obvizard could not open the folder picker."
                : "Obvizard could not open the file picker."
            : check.isError
              ? "Obvizard could not check this path."
              : "";
    const kind = error ? "error" : pending ? "pending" : result ? (result.ok ? "ok" : "error") : "";

    return (
        <div
            className="setting-row"
            hidden={program && config.agent !== field}
            data-agent-field={program ? field : undefined}
        >
            <label className="setting-label" htmlFor={field}>
                {label}
            </label>
            <div className="setting-control">
                <div className="input-row">
                    <input
                        id={field}
                        key={config[field]}
                        defaultValue={config[field]}
                        spellCheck={false}
                        aria-describedby={hint ? field + "-hint" : undefined}
                        aria-invalid={result ? !result.ok : undefined}
                        placeholder={placeholder}
                        onChange={() => setEditing(true)}
                        onBlur={(event) => {
                            if (editing) {
                                update({ [field]: event.target.value.trim() }, field);
                                setEditing(false);
                            }
                        }}
                    />
                    <button
                        type="button"
                        className="button secondary"
                        data-field={field}
                        disabled={choose.isPending}
                        aria-label={"Choose " + (pathFields[field].choose ?? "the " + label)}
                        onClick={() => choose.mutate(field)}
                    >
                        {folder ? "Choose folder…" : program ? "Choose…" : "Choose file…"}
                    </button>
                </div>
                <p
                    className="field-status"
                    id={field + "-check"}
                    data-kind={kind}
                    aria-live="polite"
                >
                    {error || (pending ? "Checking…" : result?.message)}
                </p>
                {hint && (
                    <p className="field-hint" id={field + "-hint"}>
                        {hint}
                    </p>
                )}
            </div>
        </div>
    );
}

export function Settings() {
    const { settings } = useShell();
    const preferences = usePreferences();
    const { config, setAgent, effort, changeEffort, missing, save, update } = preferences;

    useEffect(() => {
        if (settings && missing) {
            document.getElementById("instructions")?.focus();
        }
    }, [settings, missing]);

    return (
        <section id="settings-view" aria-labelledby="settings-title" hidden={!settings}>
            <div className="settings-page">
                <header className="settings-header">
                    <h1 id="settings-title">Settings</h1>
                    <p>
                        Obvizard only reads from GitHub and never changes anything there. Changes
                        save automatically.
                    </p>
                </header>
                <form
                    id="settings-form"
                    className="settings-form"
                    noValidate
                    onSubmit={(event) => event.preventDefault()}
                >
                    <section className="settings-card" aria-labelledby="engine-title">
                        <header>
                            <h2 id="engine-title">Assistant</h2>
                            <p>Who checks your pull requests, and how thoroughly.</p>
                        </header>
                        <SettingRow id="agent" label="Assistant">
                            <div className="segmented-control">
                                {([Kind.KindClaude, Kind.KindCodex] as const).map((agent) => (
                                    <label key={agent} className="segment">
                                        <input
                                            type="radio"
                                            name="agent"
                                            value={agent}
                                            data-set-agent={agent}
                                            checked={config.agent === agent}
                                            onChange={() => setAgent(agent)}
                                        />
                                        <span>{assistantName(agent)}</span>
                                    </label>
                                ))}
                            </div>
                        </SettingRow>
                        <SettingRow id="effort" label="Effort">
                            <div className="segmented-control">
                                {levels.map((level) => (
                                    <label key={level} className="segment">
                                        <input
                                            type="radio"
                                            name="effort"
                                            value={level}
                                            checked={effort === level}
                                            onChange={() => changeEffort(level)}
                                        />
                                        <span>{effortName(level)}</span>
                                    </label>
                                ))}
                            </div>
                        </SettingRow>
                        <p className="gold-note" id="sharing-notice" aria-live="polite">
                            <Icon name="shield" />
                            <span id="sharing-notice-text">{sharingReminder(config.agent)}</span>
                        </p>
                    </section>
                    <Appearance />
                    <section className="settings-card" aria-labelledby="guidelines-title">
                        <header>
                            <h2 id="guidelines-title">What to look out for</h2>
                            <p>
                                Your review guidelines, added to every check, and the skills you
                                choose from.
                            </p>
                        </header>
                        <PathField field="instructions" />
                        <PathField field="skills" />
                        <PathField field={Kind.KindClaude} />
                        <PathField field={Kind.KindCodex} />
                        <label className="switch-row">
                            <Switch
                                id="preselect-context"
                                checked={!!config.preselectContext}
                                onChange={(on) => update({ preselectContext: on })}
                                tinted
                                size="small"
                            />
                            <span>
                                <strong>Also check the related repository</strong>
                                <span className="field-hint">
                                    Only for repositories that have one. You can still turn it off
                                    for a single check.
                                </span>
                            </span>
                        </label>
                        <label className="switch-row">
                            <Switch
                                id="preselect-discussion"
                                checked={!!config.preselectDiscussion}
                                onChange={(on) => update({ preselectDiscussion: on })}
                                tinted
                                size="small"
                            />
                            <span>
                                <strong>Also share the discussion</strong>
                                <span className="field-hint">
                                    The description of each pull request, the issues it closes and
                                    its review comments. You can still turn it off for a single
                                    check.
                                </span>
                            </span>
                        </label>
                        <label className="switch-row">
                            <Switch
                                id="preselect-ci"
                                checked={!!config.preselectCI}
                                onChange={(on) => update({ preselectCI: on })}
                                tinted
                                size="small"
                            />
                            <span>
                                <strong>Also share the CI results</strong>
                                <span className="field-hint">
                                    What CI reported to GitHub for the head commit. You can still
                                    turn it off for a single check.
                                </span>
                            </span>
                        </label>
                    </section>
                    <Cache>
                        <PathField field="localClones" />
                    </Cache>
                    <About />
                    <p
                        id="workspace-status"
                        className="field-status"
                        role="status"
                        data-kind={missing || save.isError ? "error" : ""}
                    >
                        {missing
                            ? "Choose your check guidelines first. Then start the check again."
                            : save.isError && "Obvizard could not save your settings. Try again."}
                    </p>
                </form>
            </div>
        </section>
    );
}

const modes: readonly { value: Mode; label: string; icon: "sun" | "moon" | "monitor" }[] = [
    { value: "light", label: "Light", icon: "sun" },
    { value: "dark", label: "Dark", icon: "moon" },
    { value: "system", label: "System", icon: "monitor" },
];

/** Mode and accent colour: native radios, so arrow keys move the choice; each applies right away. */
function Appearance() {
    const { mode, accent, changeTheme, changeAccent } = usePreferences();
    // Only the accents Go accepts can be chosen: one it doesn't know couldn't be saved.
    const { accents } = useLimits();
    const offered = palettes.filter((palette) => accents?.includes(palette.id));
    return (
        <section className="settings-card" aria-labelledby="appearance-title">
            <header>
                <h2 id="appearance-title">Appearance</h2>
            </header>
            <SettingRow id="mode" label="Mode">
                <div className="segmented-control">
                    {modes.map(({ value, label, icon }) => (
                        <label key={value} className="segment">
                            <input
                                type="radio"
                                name="mode"
                                value={value}
                                checked={mode === value}
                                onChange={() => changeTheme(value)}
                            />
                            <Icon name={icon} size={16} />
                            <span>{label}</span>
                        </label>
                    ))}
                </div>
            </SettingRow>
            <SettingRow
                id="accent"
                label="Accent colour"
                hint="Buttons, selection and the wizard's hat. Severity colours never change."
            >
                <div className="accent-grid">
                    {offered.map((palette) => (
                        <label
                            key={palette.id}
                            className="accent-tile"
                            style={
                                {
                                    "--hat": palette.hat,
                                    "--hat-edge": palette.edge,
                                    "--swatch-light": palette.light,
                                    "--swatch-dark": palette.dark,
                                } as React.CSSProperties
                            }
                        >
                            <input
                                type="radio"
                                name="accent"
                                value={palette.id}
                                checked={accent === palette.id}
                                onChange={() => changeAccent(palette.id)}
                            />
                            <Wizard size={32} />
                            <span className="accent-name">
                                {palette.name}
                                <span className="accent-swatch" aria-hidden="true" />
                            </span>
                            <Icon name="check" size={14} />
                        </label>
                    ))}
                </div>
            </SettingRow>
        </section>
    );
}
