import { type Context, createContext, useContext } from "react";
import type { Limits } from "../bindings/obvizard/internal/app";
import type { Draft } from "./lib/drafts";
import type { usePreferencesState } from "./settings/use_preferences";
import type { Notice } from "./ui/feedback";
import type { useChecksState } from "./use_checks";

/**
 * The state of the app, one context per area, so a component renders again only for what it reads:
 * a progress message of a check doesn't reach Settings, and a toast doesn't reach the report.
 * The providers are in providers.tsx.
 */

/** Tells the person what happened. These never change: calling them causes no render. */
export interface Feedback {
    /** Shows an error above the check, or clears it with "". */
    warn: (text: string) => void;
    notify: (next: Notice) => void;
    dismiss: (undo?: boolean) => void;
    copy: (text: string) => Promise<void>;
}

/** What `warn` and `notify` currently show. */
export interface Notices {
    error: string;
    notice?: Notice;
}

export type Preferences = ReturnType<typeof usePreferencesState>;
export type Checks = ReturnType<typeof useChecksState>;

export interface Question {
    title: string;
    description: string;
    action: string;
    tone: "danger" | "primary";
    resolve: (confirmed: boolean) => void;
}

/** Which page and dialogs are open. */
export interface Shell {
    settings: boolean;
    /** The link the "new check" dialog opens with, or undefined while it is closed. */
    composer?: string;
    /** The check waiting for approval. */
    approval?: Draft;
    question?: Question;
}

/** What opens pages and dialogs, and acts on the checks through them. */
export interface ShellActions {
    setSettings: (open: boolean) => void;
    setComposer: (primary: string | undefined) => void;
    setApproval: (draft: Draft | undefined) => void;
    compose: (primary?: string) => void;
    findCheck: () => void;
    start: (item: Draft) => void;
    /** Separates or removes a check. `ask` confirms even when no report would be lost. */
    edit: (item: Draft, split: boolean, ask?: boolean) => Promise<void>;
    confirm: (
        title: string,
        description: string,
        action: string,
        tone?: Question["tone"]
    ) => Promise<boolean>;
    answer: (agreed: boolean) => void;
}

/** The bounds Go enforces, which the page stays within before asking. */
export const LimitsContext = createContext<Limits | null>(null);
/** The app's version, as Go says it: "" while the app loads, or when the build doesn't say. */
export const VersionContext = createContext("");
export const FeedbackContext = createContext<Feedback | null>(null);
export const NoticesContext = createContext<Notices | null>(null);
/** Also read directly while the app loads: there are no preferences or checks yet. */
export const PreferencesContext = createContext<Preferences | null>(null);
export const ChecksContext = createContext<Checks | null>(null);
export const ShellContext = createContext<Shell | null>(null);
export const ShellActionsContext = createContext<ShellActions | null>(null);

function useRequired<T>(context: Context<T | null>): T {
    const value = useContext(context);
    if (!value) {
        throw new Error("Missing Obvizard provider");
    }
    return value;
}

export const useLimits = () => useRequired(LimitsContext);
export const useVersion = () => useContext(VersionContext);
export const useFeedback = () => useRequired(FeedbackContext);
export const useNotices = () => useRequired(NoticesContext);
export const usePreferences = () => useRequired(PreferencesContext);
export const useChecks = () => useRequired(ChecksContext);
export const useShell = () => useRequired(ShellContext);
export const useShellActions = () => useRequired(ShellActionsContext);
