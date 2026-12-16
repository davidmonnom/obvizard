import { type ReactNode, useCallback, useMemo, useState } from "react";
import type { State } from "../bindings/obvizard/internal/app";
import {
    ChecksContext,
    type Feedback,
    FeedbackContext,
    LimitsContext,
    type Notices,
    NoticesContext,
    PreferencesContext,
    type Question,
    type Shell,
    type ShellActions,
    ShellActionsContext,
    ShellContext,
    useChecks,
    useFeedback,
    useLimits,
    usePreferences,
    VersionContext,
} from "./app";
import { draftKey, type Draft } from "./lib/drafts";
import { errorMessage } from "./lib/errors";
import { isTyping, useShortcut } from "./lib/hooks";
import { draftUrls, pairLabel } from "./lib/pulls";
import { copyText } from "./lib/report";
import { isActive } from "./lib/reviews";
import { usePreferencesState } from "./settings/use_preferences";
import { useFeedbackState } from "./ui/feedback";
import { useChecksState } from "./use_checks";

interface Props {
    children: ReactNode;
}

function FeedbackProvider({ children }: Props) {
    const { error, notice, warn, notify, dismiss } = useFeedbackState();
    const copy = useCallback(
        async (text: string) => {
            try {
                await copyText(text);
                notify({ text: "Copied to clipboard", done: true });
            } catch {
                warn("Obvizard couldn't copy to the clipboard.");
            }
        },
        [notify, warn]
    );
    const feedback = useMemo<Feedback>(
        () => ({ warn, notify, dismiss, copy }),
        [warn, notify, dismiss, copy]
    );
    const notices = useMemo<Notices>(() => ({ error, notice }), [error, notice]);
    return (
        <FeedbackContext value={feedback}>
            <NoticesContext value={notices}>{children}</NoticesContext>
        </FeedbackContext>
    );
}

function PreferencesProvider({ saved, children }: Props & { saved: State["preferences"] }) {
    const { warn } = useFeedback();
    const preferences = usePreferencesState(saved ?? {}, warn, useLimits());
    return <PreferencesContext value={preferences}>{children}</PreferencesContext>;
}

function ChecksProvider({ saved, children }: Props & { saved: State["reviews"] }) {
    const { warn } = useFeedback();
    const checks = useChecksState(saved ?? [], warn, useLimits().journalEntries);
    return <ChecksContext value={checks}>{children}</ChecksContext>;
}

/** The pages and dialogs, the actions that go through them, and the app's keyboard shortcuts. */
function ShellProvider({ children }: Props) {
    const feedback = useFeedback();
    const preferences = usePreferences();
    const checks = useChecks();
    const { queue, selected, run, draft, drafts, saving } = checks;
    const [settings, setSettings] = useState(false);
    const [composer, setComposer] = useState<string>();
    const [approval, setApproval] = useState<Draft>();
    const [question, setQuestion] = useState<Question>();

    function confirm(
        title: string,
        description: string,
        action: string,
        tone: Question["tone"] = "danger"
    ) {
        return new Promise<boolean>((resolve) =>
            setQuestion({ title, description, action, tone, resolve })
        );
    }

    function findCheck() {
        setSettings(false);
        requestAnimationFrame(() =>
            document.querySelector<HTMLInputElement>("#queue-search")?.select()
        );
    }

    function compose(primary = "") {
        if (!saving) {
            setComposer(primary);
        }
    }

    function start(item: Draft) {
        if (isActive(queue.runs.get(draftKey(item)))) {
            return;
        }
        if (!preferences.config.instructions) {
            setSettings(true);
            preferences.setMissing(true);
            return;
        }
        setApproval(item);
    }

    async function edit(item: Draft, split: boolean, ask = false) {
        const current = queue.runs.get(draftKey(item));
        if (saving || isActive(current)) {
            return;
        }
        if (current?.report || ask) {
            const agreed = split
                ? await confirm(
                      "Check them separately?",
                      "Obvizard will make one check per pull request and delete the combined report.",
                      "Separate them"
                  )
                : await confirm(
                      "Remove this check?",
                      current?.report
                          ? `${pairLabel(item)} and its report will be deleted from Obvizard.`
                          : `${pairLabel(item)} will be removed from your checks.`,
                      "Remove"
                  );
            if (!agreed) {
                return;
            }
        }
        const replacements = split ? draftUrls(item).map((primary) => ({ primary })) : [];
        try {
            await checks.save(drafts.flatMap((entry) => (entry === item ? replacements : [entry])));
            if (replacements[0]) {
                checks.reveal(replacements[0]);
            } else {
                requestAnimationFrame(() =>
                    (
                        document.querySelector<HTMLButtonElement>(".queue-row[aria-current]") ??
                        document.getElementById("new-review")
                    )?.focus({ preventScroll: true })
                );
            }
            feedback.warn("");
            feedback.notify({
                text: split ? "The pull requests are now separate checks." : "Check removed.",
            });
        } catch (error) {
            feedback.warn(
                errorMessage(
                    error,
                    split
                        ? "Obvizard couldn't separate them."
                        : "Obvizard couldn't remove the check."
                )
            );
        }
    }

    function answer(agreed: boolean) {
        question?.resolve(agreed);
        setQuestion(undefined);
    }

    useShortcut((event) => {
        const command = (event.metaKey || event.ctrlKey) && !event.shiftKey && !event.altKey;
        const key = event.key.toLowerCase();
        if (command && ["n", "f", "k", ",", "enter"].includes(key)) {
            event.preventDefault();
            if (question || composer !== undefined || approval) {
                return;
            }
            if (key === "n") {
                compose();
            } else if (key === ",") {
                setSettings(true);
            } else if (key === "enter") {
                if (draft && !settings && !saving) {
                    start(draft);
                }
            } else {
                findCheck();
            }
        } else if (
            key === "escape" &&
            !settings &&
            !isTyping(event) &&
            isActive(run) &&
            !document.querySelector("dialog[open]")
        ) {
            event.preventDefault();
            void queue.cancel(selected);
        }
    });

    const shell = useMemo<Shell>(
        () => ({ settings, composer, approval, question }),
        [settings, composer, approval, question]
    );
    // The actions read the checks and preferences of this render, so they change with them:
    // what only needs to know which page or dialog is open reads the shell instead.
    const actions: ShellActions = {
        setSettings,
        setComposer,
        setApproval,
        compose,
        findCheck,
        start,
        edit,
        confirm,
        answer,
    };
    return (
        <ShellContext value={shell}>
            <ShellActionsContext value={actions}>{children}</ShellActionsContext>
        </ShellContext>
    );
}

/**
 * Everything the app shares, from the state loaded at startup. Each provider keeps its own state
 * and renders `children` as it received them, so a change only renders what reads its context.
 */
export function AppProviders({ initial, children }: Props & { initial: State }) {
    return (
        <LimitsContext value={initial.limits}>
            <VersionContext value={initial.version}>
                <FeedbackProvider>
                    <PreferencesProvider saved={initial.preferences}>
                        <ChecksProvider saved={initial.reviews}>
                            <ShellProvider>{children}</ShellProvider>
                        </ChecksProvider>
                    </PreferencesProvider>
                </FeedbackProvider>
            </VersionContext>
        </LimitsContext>
    );
}
