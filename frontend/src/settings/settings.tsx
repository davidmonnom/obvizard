import { useEffect, useState } from "react";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { useApp } from "../app";
import { assistantName, names, sharingReminder } from "../lib/assistant";
import { effortName, levels } from "../lib/effort";
import { type Mode, palettes } from "../lib/palettes";
import { Icon } from "../ui/icon";
import { Wizard } from "../ui/wizard";
import { Cache } from "./cache";
import type { Field } from "./use_preferences";

function PathField({ field }: { field: Field }) {
    const { preferences } = useApp();
    const { config, report, choose, update, check, showResult } = preferences;
    const [editing, setEditing] = useState(false);
    const instructions = field === "instructions";
    const label = instructions ? "Guidelines file" : assistantName(field) + " program";
    const result = !editing && showResult(field) ? report?.[field] : undefined;
    const choosing = choose.variables === field;
    const pending = !editing && check.isFetching && showResult(field);
    const error =
        choosing && choose.isError
            ? "Obvizard could not open the file picker."
            : check.isError
              ? "Obvizard could not check this path."
              : "";
    const kind = error ? "error" : pending ? "pending" : result ? (result.ok ? "ok" : "error") : "";

    return (
        <div
            className="field"
            hidden={!instructions && config.agent !== field}
            data-agent-field={instructions ? undefined : field}
        >
            <label htmlFor={field}>{label}</label>
            <div className="input-row">
                <input
                    id={field}
                    key={config[field]}
                    defaultValue={config[field]}
                    spellCheck={false}
                    aria-invalid={result ? !result.ok : undefined}
                    placeholder={instructions ? "A Markdown file" : "Found automatically"}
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
                    aria-label={instructions ? "Choose the guidelines file" : "Choose the " + label}
                    onClick={() => choose.mutate(field)}
                >
                    {instructions ? "Choose file…" : "Choose…"}
                </button>
            </div>
            <p className="field-status" id={field + "-check"} data-kind={kind} aria-live="polite">
                {error || (pending ? "Checking…" : result?.message)}
            </p>
        </div>
    );
}

export function Settings() {
    const { settings, preferences } = useApp();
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
                        Obvizard only reads from GitHub. It never changes anything there. Your
                        changes save automatically.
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
                            <p>Choose who checks your pull requests and how thoroughly.</p>
                        </header>
                        <fieldset className="choice-group">
                            <legend>Choose one</legend>
                            {([Kind.KindClaude, Kind.KindCodex] as const).map((agent) => (
                                <label key={agent} className="choice-card">
                                    <input
                                        type="radio"
                                        name="agent"
                                        value={agent}
                                        data-set-agent={agent}
                                        checked={config.agent === agent}
                                        onChange={() => setAgent(agent)}
                                    />
                                    <span>
                                        <strong>{assistantName(agent)}</strong>
                                        <span>
                                            {`Your guidelines, PR details and code excerpts go to ${names[agent].provider}.`}
                                        </span>
                                    </span>
                                </label>
                            ))}
                        </fieldset>
                        <fieldset className="settings-group">
                            <legend>Effort</legend>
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
                        </fieldset>
                        <p className="gold-note" id="sharing-notice" aria-live="polite">
                            <Icon name="shield" />
                            <span id="sharing-notice-text">{sharingReminder(config.agent)}</span>
                        </p>
                    </section>
                    <Appearance />
                    <section className="settings-card" aria-labelledby="guidelines-title">
                        <header>
                            <h2 id="guidelines-title">What to look out for</h2>
                            <p>Your review guidelines, added to every check.</p>
                        </header>
                        <PathField field="instructions" />
                        <label className="switch-row">
                            <input
                                type="checkbox"
                                role="switch"
                                id="preselect-context"
                                checked={!!config.preselectContext}
                                onChange={(event) =>
                                    update({ preselectContext: event.target.checked })
                                }
                            />
                            <span>
                                <strong>Also check the related repository</strong>
                                <span className="field-hint">
                                    Only for repositories that have one. You can still turn it off
                                    for a single check.
                                </span>
                            </span>
                        </label>
                        <details className="advanced">
                            <summary>Show advanced options</summary>
                            <PathField field={Kind.KindClaude} />
                            <PathField field={Kind.KindCodex} />
                        </details>
                    </section>
                    <Cache />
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
    const { mode, accent, changeTheme, changeAccent } = useApp().preferences;
    return (
        <section className="settings-card" aria-labelledby="appearance-title">
            <header>
                <h2 id="appearance-title">Appearance</h2>
                <p>Changes apply right away.</p>
            </header>
            <fieldset className="settings-group">
                <legend>Mode</legend>
                <div className="segmented-control mode-switch">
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
            </fieldset>
            <fieldset className="settings-group" aria-describedby="accent-note">
                <legend>Accent colour</legend>
                <div className="accent-grid">
                    {palettes.map((palette) => (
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
                            <Icon name="check" size={18} />
                        </label>
                    ))}
                </div>
            </fieldset>
            <p className="field-hint" id="accent-note">
                The accent colours buttons, selection and the wizard's hat. Severity colours never
                change.
            </p>
        </section>
    );
}
