import { useEffect, useRef, useState, type ReactNode } from "react";
import { useChecks, useFeedback, usePreferences, useShellActions } from "../app";
import { assistantName, isAssistant, names } from "../lib/assistant";
import { maxPulls, type Draft } from "../lib/drafts";
import { effortName, isLevel, labels } from "../lib/effort";
import { draftUrls, openGitHub } from "../lib/pulls";
import { reportMarkdown } from "../lib/report";
import { isActive } from "../lib/reviews";
import { Kbd } from "../ui/common";
import { Icon } from "../ui/icon";
import { ariaShortcut, shortcut } from "../lib/platform";

function Menu({ summary, children }: { summary?: string; children: ReactNode }) {
    const [open, setOpen] = useState(false);
    const wrapper = useRef<HTMLDivElement>(null);
    const toggle = useRef<HTMLButtonElement>(null);
    const role = summary ? "dialog" : "menu";

    useEffect(() => {
        if (!open) {
            return;
        }
        wrapper.current?.querySelector<HTMLElement>(".menu-list button, select")?.focus();
        function onOutside(event: PointerEvent) {
            if (!event.composedPath().includes(wrapper.current!)) {
                setOpen(false);
            }
        }
        document.addEventListener("pointerdown", onOutside, true);
        return () => document.removeEventListener("pointerdown", onOutside, true);
    }, [open]);

    function close() {
        setOpen(false);
        toggle.current?.focus();
    }

    return (
        <div
            className="menu"
            ref={wrapper}
            onBlur={(event) => {
                if (event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) {
                    setOpen(false);
                }
            }}
            onKeyDown={(event) => {
                if (open && event.key === "Escape") {
                    event.preventDefault();
                    close();
                }
            }}
        >
            <button
                ref={toggle}
                className={summary ? "check-button-options" : "icon-button"}
                aria-expanded={open}
                aria-haspopup={role}
                aria-label={summary ? "Check options: " + summary : "More actions"}
                onClick={() => setOpen(!open)}
            >
                <Icon name={summary ? "chevronDown" : "more"} />
                {summary && <span className="visually-hidden">{summary}</span>}
            </button>
            {open && (
                <div
                    className={summary ? "menu-list check-options" : "menu-list"}
                    role={role}
                    aria-label={summary ? "Check options" : "More actions"}
                    onClick={summary ? undefined : close}
                >
                    {children}
                </div>
            )}
        </div>
    );
}

function Options() {
    const preferences = usePreferences();
    const { config, effort, setAgent, changeEffort } = preferences;

    return (
        <Menu summary={assistantName(config.agent) + " · " + effortName(effort)}>
            <label className="check-option">
                <span className="check-option-title">Who reads the code</span>
                <span className="check-select">
                    <select
                        className="effort-select"
                        aria-label="Assistant that reads the code"
                        title="Assistant that reads the code. Also set in Settings."
                        value={config.agent}
                        onChange={({ target }) => {
                            if (isAssistant(target.value)) {
                                setAgent(target.value);
                            }
                        }}
                    >
                        {Object.entries(names).map(([key, agent]) => (
                            <option value={key} key={key}>
                                {agent.name}
                            </option>
                        ))}
                    </select>
                    <Icon name="chevronDown" />
                </span>
                <span className="check-option-hint">Also set in Settings.</span>
            </label>
            <label className="check-option">
                <span className="check-option-title">How thorough</span>
                <span className="check-select">
                    <select
                        className="effort-select"
                        aria-label="How thorough the check is"
                        title="How thorough the check is. A thorough check takes longer and uses more of your assistant's usage."
                        value={effort}
                        onChange={({ target }) => {
                            if (isLevel(target.value)) {
                                changeEffort(target.value);
                            }
                        }}
                    >
                        {Object.entries(labels).map(([key, label]) => (
                            <option value={key} key={key}>
                                {label}
                            </option>
                        ))}
                    </select>
                    <Icon name="chevronDown" />
                </span>
                <span className="check-option-hint">
                    Thorough takes longer and uses more of the assistant's usage.
                </span>
            </label>
        </Menu>
    );
}

export function Actions({ draft }: { draft: Draft }) {
    const checks = useChecks();
    const { copy } = useFeedback();
    const { edit, compose, start } = useShellActions();
    const { run, queue, selected, saving } = checks;
    if (isActive(run)) {
        const waiting = run?.status === "stopping" && !run.stopFailed;
        return (
            <button
                className="button secondary small"
                disabled={waiting}
                aria-keyshortcuts="Escape"
                onClick={() => queue.cancel(selected)}
            >
                {waiting ? "Stopping…" : "Stop check"}
                <Kbd>Esc</Kbd>
            </button>
        );
    }

    const report = run?.report;
    const again = run?.status === "done";
    const action = again ? "Check again" : run ? "Try again" : "Start the check";
    return (
        <>
            {report && (
                <button
                    className="button secondary small toolbar-copy"
                    title="Copy report"
                    aria-label="Copy report"
                    onClick={() => copy(reportMarkdown(report, draft))}
                >
                    <Icon name="copy" />
                    <span>Copy report</span>
                </button>
            )}
            <div className="check-button primary">
                <button
                    className="check-button-start"
                    aria-label={action}
                    disabled={saving}
                    aria-keyshortcuts={ariaShortcut("Enter")}
                    // The shortcut lives in the tooltip, as on the other buttons.
                    title={`${action}  ${shortcut("Enter")}`}
                    onClick={() => start(draft)}
                >
                    {again && <Icon name="rerun" />}
                    <span>{action}</span>
                </button>
                <Options />
            </div>
            <Menu>
                {draftUrls(draft).length < maxPulls && (
                    <button role="menuitem" onClick={() => compose(draft.primary)}>
                        Add a related pull request…
                    </button>
                )}
                {draft.companion && (
                    <button role="menuitem" onClick={() => edit(draft, true)}>
                        Check them separately
                    </button>
                )}
                <button role="menuitem" onClick={() => openGitHub(draft.primary, true)}>
                    See the changed files on GitHub
                </button>
                <button role="menuitem" className="destructive" onClick={() => edit(draft, false)}>
                    Remove from Obvizard…
                </button>
            </Menu>
        </>
    );
}
