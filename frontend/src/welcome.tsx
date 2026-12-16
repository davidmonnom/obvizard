import { useFeedback, usePreferences, useShellActions } from "./app";
import { assistantName, assistantShortName } from "./lib/assistant";
import { Icon } from "./ui/icon";
import { Kbd } from "./ui/common";
import { ariaShortcut, shortcut } from "./lib/platform";

export function Welcome() {
    const preferences = usePreferences();
    const { compose, setSettings } = useShellActions();
    const feedback = useFeedback();
    const { config, report, choose } = preferences;
    const { agent } = config;
    const reader = assistantShortName(agent);
    const steps = [
        [
            "instructions",
            "Your check guidelines",
            `A Markdown file with what ${reader} should look out for.`,
        ],
        [
            agent,
            `${reader} is connected`,
            `Obvizard uses the ${assistantName(agent)} app signed in on this computer.`,
        ],
    ] as const;
    const current = steps.findIndex(([field]) => report && !report[field].ok);

    if (report && current === -1) {
        return (
            <div className="empty-state">
                <h2>No checks yet</h2>
                <p>Paste a pull request link or number to get your first review.</p>
                <button
                    className="button primary"
                    aria-keyshortcuts={ariaShortcut("N")}
                    onClick={() => compose()}
                >
                    Check a pull request<Kbd>{shortcut("N")}</Kbd>
                </button>
            </div>
        );
    }

    return (
        <div className="welcome">
            <div className="brand-hero">
                <div>
                    <strong className="brand-name">Obvizard</strong>
                    <span>Catch the obvious before you review.</span>
                </div>
            </div>
            <h1>Let's get you set up</h1>
            <p className="welcome-intro">
                {`Obvizard takes a first pass at a pull request. ${reader} reads the change and points out obvious bugs and clear points of attention. It doesn't replace your review: it gets you to the interesting part faster. Two things to set up, once.`}
            </p>
            <ol className="card setup-list">
                {steps.map(([field, title, description], index) => {
                    const result = report?.[field];
                    const ok = result?.ok;
                    const program = field !== "instructions";
                    const active = index === current;
                    const variant = ok ? "ghost" : active ? "primary" : "secondary";
                    return (
                        <li
                            className="setup-step"
                            key={field}
                            data-state={ok ? "ok" : active ? "current" : "todo"}
                        >
                            <span className="step-num">
                                {ok ? <Icon name="check" /> : index + 1}
                            </span>
                            <div>
                                <strong>{title}</strong>
                                <p>
                                    {ok ? (program ? result.message : config[field]) : description}
                                </p>
                                {result && !ok && active && (program || config[field]) && (
                                    <p className="setup-error">{result.message}</p>
                                )}
                            </div>
                            {program ? (
                                ok ? (
                                    <span />
                                ) : (
                                    <button
                                        className="button secondary"
                                        onClick={() => setSettings(true)}
                                    >
                                        Open settings
                                    </button>
                                )
                            ) : (
                                <button
                                    className={"button " + variant}
                                    disabled={choose.isPending}
                                    onClick={() =>
                                        choose.mutate(field, {
                                            onError: () =>
                                                feedback.warn(
                                                    "Obvizard couldn't open the file picker."
                                                ),
                                        })
                                    }
                                >
                                    {ok ? "Change" : "Choose a file…"}
                                </button>
                            )}
                        </li>
                    );
                })}
            </ol>
            <p className="welcome-note">
                Obvizard never changes anything on GitHub. You can change these choices later in
                Settings.
            </p>
        </div>
    );
}
