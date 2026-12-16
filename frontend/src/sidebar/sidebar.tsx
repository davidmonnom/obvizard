import { useContext, type KeyboardEvent, type PointerEvent } from "react";
import {
    ChecksContext,
    PreferencesContext,
    ShellActionsContext,
    ShellContext,
    useChecks,
    useLimits,
    usePreferences,
    useShellActions,
} from "../app";
import { type Draft, draftKey } from "../lib/drafts";
import { draftRepositories, draftTitle, pairLabel, prNumber, rawTitle } from "../lib/pulls";
import { isActive } from "../lib/reviews";
import { usePullTitles } from "../lib/use_pull_titles";
import { outcome } from "../lib/status";
import { Kbd, ManaBar, RelativeTime } from "../ui/common";
import { Brand } from "../ui/decoration";
import { Icon } from "../ui/icon";
import { Switch } from "../ui/switch";
import { runningStep, statusFilters } from "../lib/groups";
import { clampWidth, sidebarWidths } from "../settings/use_preferences";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { UpdateButton } from "./update_button";
import { UsagePanel, UsageView } from "./usage";
import { ariaShortcut, shortcut } from "../lib/platform";

const partialTitle = "Partial check: some parts couldn't be checked";

/** Below this many finished checks, a filter only adds noise. */
const filterThreshold = 5;

/** Narrows the list to checks with something to fix, to look at, or nothing left. */
function QueueFilters() {
    const checks = useContext(ChecksContext);
    if (!checks) {
        return null;
    }
    const { counts, filter, setFilter } = checks;
    const finished = counts.fix + counts.look + counts.clear;
    const kinds = [counts.fix, counts.look, counts.clear].filter(Boolean).length;
    if (filter === "all" && (finished < filterThreshold || kinds < 2)) {
        return null;
    }
    return (
        <div className="queue-filters" role="group" aria-label="Show checks">
            {/* No "All" pill: pressing the chosen filter again shows every check. */}
            {statusFilters.map(([value, label, description]) =>
                value !== "all" && (counts[value] > 0 || value === filter) ? (
                    <button
                        key={value}
                        type="button"
                        className="queue-filter"
                        data-filter={value}
                        aria-pressed={filter === value}
                        title={filter === value ? "Show all checks" : description}
                        onClick={() => setFilter(filter === value ? "all" : value)}
                    >
                        {label}
                        <span className="queue-filter-count">{counts[value]}</span>
                        {filter === value && <Icon name="close" size={12} />}
                    </button>
                ) : null
            )}
        </div>
    );
}

/** Every card is 64px: the title on one line, then where it comes from and its status. */
function QueueRow({ draft }: { draft: Draft }) {
    const checks = useChecks();
    const { setSettings, edit } = useShellActions();
    const key = draftKey(draft);
    const run = checks.runs.get(key);
    const active = isActive(run);
    const step = run && active ? runningStep(run) : null;
    const state = outcome(run);
    const titles = usePullTitles(draft, run);
    const title = draftTitle(draft, run, titles.fetched);
    // The title is on its way: keep its place instead of showing a stand-in.
    const loading = !title && (active || titles.loading);
    const label = title ?? (loading ? undefined : pairLabel(draft));
    const when = active
        ? undefined
        : (run?.ended ?? (run?.status === "done" ? undefined : run?.started));
    // Without a title, line 1 already names the pull request and its number.
    const origin =
        label && !title
            ? draftRepositories(draft)
            : `${draftRepositories(draft)} · #${prNumber(draft.primary)}`;

    return (
        <div className="queue-item" data-removable={!active || undefined}>
            <button
                className="queue-row"
                data-queue-key={key}
                aria-current={key === checks.selected || undefined}
                aria-busy={loading || undefined}
                title={rawTitle(draft, run, titles.fetched)}
                onClick={() => {
                    checks.select(key);
                    setSettings(false);
                }}
            >
                <span className="queue-line">
                    {label ? (
                        <span className="queue-title">{label}</span>
                    ) : (
                        <span
                            className="skeleton queue-title-skeleton"
                            aria-label="Loading the title"
                        />
                    )}
                </span>
                <span className="queue-line queue-sub">
                    <span className="queue-meta">
                        {origin}
                        {when ? (
                            <>
                                {origin && " · "}
                                <RelativeTime at={when} />
                            </>
                        ) : null}
                    </span>
                    {step ? (
                        <span
                            className="queue-step"
                            title={step.text}
                            aria-label={step.label || step.text}
                        >
                            {step.count || step.text}
                        </span>
                    ) : (
                        run && (
                            <>
                                {state.partial && (
                                    <span className="queue-partial" title={partialTitle}>
                                        <Icon name="partial" size={12} label="Partial check" />
                                    </span>
                                )}
                                <span className="queue-status" data-tone={state.tone || undefined}>
                                    {state.text}
                                </span>
                            </>
                        )
                    )}
                </span>
                {step && <ManaBar value={step.width} />}
            </button>
            {/* A sibling, not a child: a button can't hold another button. Running checks must be stopped first. */}
            {!active && (
                <button
                    type="button"
                    className="icon-button queue-remove"
                    aria-label={`Remove ${label ?? pairLabel(draft)}`}
                    title="Remove from your checks"
                    onClick={() => void edit(draft, false, true)}
                >
                    <Icon name="close" size={14} />
                </button>
            )}
        </div>
    );
}

function Queue() {
    // Neither exists while the app loads.
    const checks = useContext(ChecksContext);
    const actions = useContext(ShellActionsContext);
    const search = checks?.search ?? "";

    function onKeydown(event: KeyboardEvent) {
        if (!checks) {
            return;
        }
        const { visible, selected, setSearch } = checks;
        const searching = event.target instanceof HTMLInputElement;
        if (searching && event.key === "Escape" && search) {
            event.preventDefault();
            setSearch("");
            return;
        }
        const direction = event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0;
        const enterList = searching && ["Enter", "ArrowDown"].includes(event.key);
        const moveInList = !searching && direction !== 0;
        if (!enterList && !moveInList) {
            return;
        }
        const index = searching
            ? 0
            : visible.findIndex((draft) => draftKey(draft) === selected) + direction;
        const row = document.querySelectorAll<HTMLButtonElement>(".queue-row")[index];
        if (row) {
            event.preventDefault();
            row.click();
            row.focus();
        }
    }

    return (
        <>
            {/* One line: the search, then the button that adds a check (the same as ⌘N or Ctrl+N). */}
            <div className="queue-tools">
                <div className="queue-search" role="search">
                    <label htmlFor="queue-search" className="visually-hidden">
                        Find a check
                    </label>
                    <Icon name="search" size={14} className="queue-search-icon" />
                    <input
                        id="queue-search"
                        type="search"
                        spellCheck={false}
                        autoComplete="off"
                        placeholder="Find a check"
                        aria-keyshortcuts={ariaShortcut("K")}
                        title="Search by title, repository, branch, link or number"
                        value={search}
                        onChange={(event) => checks?.setSearch(event.target.value)}
                        onKeyDown={onKeydown}
                    />
                    <kbd className="kbd" aria-hidden="true">
                        {shortcut("K")}
                    </kbd>
                </div>
                <button
                    id="new-review"
                    className="new-review"
                    aria-label="Check a pull request"
                    title={"Check a pull request " + shortcut("N")}
                    aria-keyshortcuts={ariaShortcut("N")}
                    onClick={() => actions?.compose()}
                >
                    <Icon name="plus" size={16} />
                </button>
            </div>
            <QueueFilters />
            <nav className="queue" aria-label="Your checks" aria-busy={!checks || undefined}>
                {checks && !checks.drafts.length && (
                    <div id="queue-empty" className="queue-empty">
                        Your checks will appear here.
                    </div>
                )}
                {checks && checks.drafts.length > 0 && !checks.visible.length && (
                    <div id="queue-no-match" className="queue-empty">
                        {search.trim()
                            ? `No pull request matches “${search.trim()}”.`
                            : "No check matches this filter."}
                        {checks.filter !== "all" && (
                            <button
                                className="link-button queue-empty-action"
                                onClick={() => checks.setFilter("all")}
                            >
                                Show all checks
                            </button>
                        )}
                    </div>
                )}
                <div id="pr-list" className="queue-list" onKeyDown={onKeydown}>
                    {checks?.groups.map(({ label, items }) => (
                        <section className="queue-group" key={label}>
                            <h2 className="queue-group-title">
                                <span>{label}</span>
                                <span className="queue-group-count">{items.length}</span>
                            </h2>
                            {items.map((item) => (
                                <QueueRow key={draftKey(item)} draft={item} />
                            ))}
                        </section>
                    ))}
                </div>
            </nav>
        </>
    );
}

function ThemeSwitch() {
    const preferences = useContext(PreferencesContext);
    const dark = preferences?.theme === "dark";
    return (
        <Switch
            checked={dark}
            onChange={(on) => preferences?.changeTheme(on ? "dark" : "light")}
            label="Dark theme"
            title={dark ? "Switch to light theme" : "Switch to dark theme"}
        >
            <Icon name="sun" size={18} />
            <Icon name="moon" size={18} />
        </Switch>
    );
}

export function Sidebar({ usage }: { usage?: string }) {
    // None of these exists while the app loads: the sidebar then shows its frame only.
    const preferences = useContext(PreferencesContext);
    const shell = useContext(ShellContext);
    const actions = useContext(ShellActionsContext);

    return (
        <aside id="sidebar" className="sidebar" aria-label="Checks" inert={!preferences}>
            <div className="titlebar-space sidebar-top" aria-hidden="true" />
            <Brand>{preferences && <UpdateButton />}</Brand>
            <Queue />
            <footer className="sidebar-footer">
                {preferences ? (
                    <UsagePanel
                        agent={preferences.config.agent}
                        saved={usage}
                        codexPath={preferences.config.codex ?? ""}
                    />
                ) : (
                    <UsageView
                        agent={Kind.KindClaude}
                        note="Shown after your first check."
                        tooltip=""
                        shown={undefined}
                    />
                )}
                <div className="footer-controls">
                    <div className="settings-track">
                        <button
                            id="nav-settings"
                            className="track-button"
                            aria-keyshortcuts={ariaShortcut("Comma")}
                            aria-current={shell?.settings ? "page" : undefined}
                            onClick={() => actions?.setSettings(!shell?.settings)}
                        >
                            <Icon name="sliders" />
                            <span className="track-label">Settings</span>
                            <Kbd>{shortcut("Comma")}</Kbd>
                        </button>
                    </div>
                    <ThemeSwitch />
                </div>
            </footer>
        </aside>
    );
}

/**
 * While dragging, the width goes to its own variable, which wins over the one React sets.
 * Clearing it always gives the column back to React, so a late frame can never leave it stale.
 */
function showWidth(width: number) {
    document.querySelector<HTMLElement>(".shell")?.style.setProperty("--drag-width", width + "px");
}

function clearWidth() {
    document.querySelector<HTMLElement>(".shell")?.style.removeProperty("--drag-width");
}

/**
 * The right edge of the sidebar, a separator: drag it or use the arrow keys to resize, between
 * 240 and 400px, or double-click to go back to 288px.
 */
export function SidebarHandle() {
    const { sidebar } = usePreferences();
    const limits = useLimits();

    function startDrag(event: PointerEvent) {
        if (event.button !== 0) {
            return;
        }
        event.preventDefault();
        const x = event.clientX;
        const from = sidebar.width;
        let now = from;
        let frame = 0;
        document.documentElement.dataset.resizing = "true";

        const move = (moved: globalThis.PointerEvent) => {
            now = clampWidth(from + moved.clientX - x, limits);
            cancelAnimationFrame(frame);
            frame = requestAnimationFrame(() => {
                showWidth(now);
                document
                    .querySelector(".sidebar-handle")
                    ?.setAttribute("aria-valuenow", String(now));
            });
        };
        // Ending a drag cancels the frame still waiting, keeps the width, then hands the column
        // back to React one frame later, once React shows it: no stale width, and no jump back.
        const release = () => {
            cancelAnimationFrame(frame);
            window.removeEventListener("pointermove", move);
            window.removeEventListener("pointerup", release);
            window.removeEventListener("pointercancel", release);
            window.removeEventListener("blur", release);
            showWidth(now);
            sidebar.resize(now);
            requestAnimationFrame(() => {
                clearWidth();
                delete document.documentElement.dataset.resizing;
            });
        };
        window.addEventListener("pointermove", move);
        window.addEventListener("pointerup", release);
        window.addEventListener("pointercancel", release);
        // A release outside the window never reaches the page: end the drag when it loses focus.
        window.addEventListener("blur", release);
    }

    function onKeydown(event: KeyboardEvent) {
        const direction = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
        if (direction) {
            event.preventDefault();
            sidebar.resize(sidebar.width + direction * sidebarWidths.step);
        }
    }

    return (
        <div
            className="sidebar-handle"
            role="separator"
            aria-orientation="vertical"
            aria-label="Sidebar width"
            aria-controls="sidebar"
            aria-valuemin={limits.minSidebarWidth}
            aria-valuemax={limits.maxSidebarWidth}
            aria-valuenow={sidebar.width}
            tabIndex={0}
            title="Drag to resize · Double-click to reset"
            onPointerDown={startDrag}
            onDoubleClick={() => sidebar.resize(sidebarWidths.initial)}
            onKeyDown={onKeydown}
        />
    );
}
