import { createContext, useContext, useState } from "react";
import type { State } from "../bindings/obvizard/internal/storage";
import { draftKey, type Draft } from "./lib/drafts";
import { draftUrls, pairLabel } from "./lib/pulls";
import { copyText } from "./lib/report";
import { isActive } from "./lib/reviews";
import { usePreferences } from "./settings/use_preferences";
import { useChecks } from "./use_checks";
import { useFeedback } from "./ui/feedback";
import { errorMessage } from "./lib/errors";
import { isTyping, useShortcut } from "./lib/hooks";

interface Question {
    title: string;
    description: string;
    action: string;
    tone: "danger" | "primary";
    resolve: (confirmed: boolean) => void;
}

export function useController(initial: State) {
    const feedback = useFeedback();
    const preferences = usePreferences(initial.preferences ?? {}, feedback.warn);
    const checks = useChecks(initial.reviews ?? [], feedback.warn);
    const { queue, selected, run, draft, drafts, saving } = checks;
    const [settings, setSettings] = useState(false);
    const [composer, setComposer] = useState<string>();
    const [approval, setApproval] = useState<Draft>();
    const [question, setQuestion] = useState<Question>();

    async function copy(text: string) {
        try {
            await copyText(text);
            feedback.notify({ text: "Copied to clipboard", done: true });
        } catch {
            feedback.warn("Obvizard couldn't copy to the clipboard.");
        }
    }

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

    /** Separates or removes a check. `ask` confirms even when no report would be lost. */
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

    return {
        feedback,
        copy,
        preferences,
        checks,
        settings,
        setSettings,
        composer,
        setComposer,
        compose,
        findCheck,
        approval,
        setApproval,
        start,
        edit,
        confirm,
        question,
        answer: (agreed: boolean) => {
            question?.resolve(agreed);
            setQuestion(undefined);
        },
    };
}

export const AppContext = createContext<ReturnType<typeof useController> | null>(null);
export function useApp() {
    const value = useContext(AppContext);
    if (!value) {
        throw new Error("Missing Obvizard provider");
    }
    return value;
}
