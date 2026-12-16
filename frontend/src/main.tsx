import "@fontsource-variable/inter";
import "@fontsource-variable/bricolage-grotesque";
import "@fontsource/pixelify-sans/latin-500.css";
import { type CSSProperties, StrictMode, useContext, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Window } from "@wailsio/runtime";
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { StorageService } from "../bindings/obvizard/internal/app";
import { Kind } from "../bindings/obvizard/internal/agent";
import type { State } from "../bindings/obvizard/internal/app";
import {
    ChecksContext,
    useChecks,
    useNotices,
    usePreferences,
    useShell,
    useShellActions,
} from "./app";
import { Approval } from "./dialogs/approval";
import { Composer } from "./dialogs/composer";
import { Confirmation } from "./dialogs/dialog";
import { assistantName, assistantShortName } from "./lib/assistant";
import type { Draft } from "./lib/drafts";
import { draftUrls, openGitHub, prNumber, repositoryOf } from "./lib/pulls";
import { Preference } from "./lib/storage";
import { AppProviders } from "./providers";
import { Actions } from "./review/actions";
import { LinkedPulls } from "./review/linked";
import { Detail } from "./review/detail";
import { Settings } from "./settings/settings";
import { Sidebar, SidebarHandle } from "./sidebar/sidebar";
import { Alert } from "./ui/common";
import { Skeleton, Sparkles } from "./ui/decoration";
import { Toasts } from "./ui/feedback";
import { Icon } from "./ui/icon";
import { Welcome } from "./welcome";

function Toolbar({ settings, draft }: { settings?: boolean; draft?: Draft }) {
    // The toolbar also shows while the app loads, before there is any app state.
    const run = useContext(ChecksContext)?.run;
    // With several pull requests, each is a chip that opens it: no separate GitHub link.
    const single = draft && !settings && draftUrls(draft).length === 1;
    return (
        <header className="toolbar">
            <div className="toolbar-inner">
                <nav id="toolbar-crumbs" className="toolbar-crumbs" aria-label="Breadcrumb">
                    {settings ? (
                        "Settings"
                    ) : !draft ? null : single ? (
                        <>
                            <span className="toolbar-repo">{repositoryOf(draft.primary)}</span>
                            <Icon name="chevron" className="toolbar-separator" />
                            <span className="toolbar-current">{`PR #${prNumber(draft.primary)}`}</span>
                        </>
                    ) : (
                        <LinkedPulls draft={draft} run={run} />
                    )}
                </nav>
                <div id="toolbar-actions" className="toolbar-actions">
                    {!settings && draft && (
                        <>
                            {single && (
                                <>
                                    <button
                                        className="toolbar-link"
                                        title="Open on GitHub"
                                        aria-label="Open on GitHub"
                                        onClick={() => openGitHub(draft.primary)}
                                    >
                                        <span>Open on GitHub</span>
                                        <Icon name="external" />
                                    </button>
                                    <span className="toolbar-divider" aria-hidden="true" />
                                </>
                            )}
                            {/* The check's actions live here, so a long title never pushes the page down. */}
                            <Actions draft={draft} />
                        </>
                    )}
                </div>
            </div>
        </header>
    );
}

function Alerts() {
    const preferences = usePreferences();
    const checks = useChecks();
    const { setSettings } = useShellActions();
    const { agent } = preferences.config;
    const other = agent === Kind.KindCodex ? Kind.KindClaude : Kind.KindCodex;
    const result = preferences.report?.[agent];
    const [online, setOnline] = useState(navigator.onLine);
    const refresh = () => setOnline(navigator.onLine);

    useEffect(() => {
        window.addEventListener("online", refresh);
        window.addEventListener("offline", refresh);
        return () => {
            window.removeEventListener("online", refresh);
            window.removeEventListener("offline", refresh);
        };
    }, []);

    return (
        <div id="page-alerts" className="page-alerts">
            {!online && (
                <Alert
                    info
                    icon="offline"
                    title="You're offline"
                    text="Obvizard can't reach GitHub. Start your checks again once you're back online."
                >
                    <button className="button secondary small" onClick={refresh}>
                        Retry now
                    </button>
                </Alert>
            )}
            {checks.drafts.length > 0 && result && !result.ok && (
                <Alert
                    icon="key"
                    title={assistantShortName(agent) + " isn't connected"}
                    text={`Sign in to ${assistantShortName(agent)}, or switch to ${assistantName(other)}, to run checks.`}
                >
                    <button className="button primary small" onClick={() => setSettings(true)}>
                        Open Settings
                    </button>
                </Alert>
            )}
        </div>
    );
}

/** The toolbar of the check shown, or of Settings. */
function CheckToolbar() {
    const { settings } = useShell();
    const { draft } = useChecks();
    return <Toolbar settings={settings} draft={draft} />;
}

/** Sparkles are for empty pages only: a report is work, not decoration. */
function EmptySparkles() {
    const { settings } = useShell();
    const { drafts } = useChecks();
    return !drafts.length && !settings ? <Sparkles /> : null;
}

function ErrorBanner() {
    const { error } = useNotices();
    return (
        <p id="pr-feedback" className="banner" role="status" hidden={!error} data-kind="error">
            {error}
        </p>
    );
}

function ReviewDetail() {
    const { draft, selected } = useChecks();
    return (
        <section id="review-detail" className="detail" aria-label="Review details">
            {draft ? <Detail key={selected} draft={draft} /> : <Welcome />}
        </section>
    );
}

function ReviewsView() {
    const { settings } = useShell();
    return (
        <section id="reviews-view" aria-label="Review" hidden={settings}>
            <ErrorBanner />
            <Alerts />
            <ReviewDetail />
        </section>
    );
}

function Dialogs() {
    const { composer, approval } = useShell();
    return (
        <>
            {composer !== undefined && <Composer primary={composer} />}
            {approval && <Approval draft={approval} />}
            <Confirmation />
        </>
    );
}

/**
 * The frame of the app. It only reads the sidebar's width: each part below reads the state it
 * shows, so a check that progresses doesn't render the whole window again.
 */
function Shell({ usage }: { usage?: string }) {
    const { sidebar } = usePreferences();
    const layout = { "--sidebar-width": sidebar.width + "px" } as CSSProperties;
    return (
        <div className="shell" style={layout}>
            <Sidebar usage={usage} />
            <SidebarHandle />
            <main className="content">
                <CheckToolbar />
                <EmptySparkles />
                <ReviewsView />
                <Settings />
            </main>
        </div>
    );
}

function Application({ initial }: { initial: State }) {
    return (
        <AppProviders initial={initial}>
            <Shell usage={initial.preferences?.[Preference.PreferenceClaudeUsage]} />
            <Toasts />
            <Dialogs />
        </AppProviders>
    );
}

function Startup() {
    const { data, error, refetch } = useQuery({
        queryKey: ["initialState"],
        queryFn: () => StorageService.Load(),
        staleTime: Infinity,
    });
    if (error) {
        return (
            <p id="storage-status" className="banner" role="status" data-kind="error">
                Obvizard couldn't open your saved checks.{" "}
                <button className="button secondary small" onClick={() => refetch()}>
                    Try again
                </button>
            </p>
        );
    }
    if (data) {
        return <Application initial={data} />;
    }

    return (
        <div className="shell" aria-busy="true">
            <Sidebar />
            <main className="content">
                <Toolbar />
                <section id="reviews-view">
                    <section className="detail" aria-busy="true">
                        <Skeleton />
                    </section>
                </section>
            </main>
        </div>
    );
}

// Remember whether the last move came from the pointer or the keyboard, for focus rings.
document.addEventListener(
    "pointerdown",
    () => (document.documentElement.dataset.input = "pointer"),
    true
);
document.addEventListener(
    "keydown",
    () => (document.documentElement.dataset.input = "keyboard"),
    true
);

// Full screen has no window buttons, so the page folds the band kept for them. The app
// reports later changes (window_darwin.go); this covers a page loaded in full screen.
void Window.IsFullscreen()
    .then((full) => {
        if (full) {
            document.documentElement.dataset.fullscreen = "true";
        }
    })
    .catch(() => undefined);

// Native IPC remains available when the computer is offline.
const client = new QueryClient({
    defaultOptions: {
        queries: { networkMode: "always", retry: false, refetchOnWindowFocus: false },
        mutations: { networkMode: "always", retry: false },
    },
});

createRoot(document.getElementById("root")!).render(
    <StrictMode>
        <QueryClientProvider client={client}>
            <Startup />
        </QueryClientProvider>
    </StrictMode>
);
