import { Fragment, type ReactNode, useLayoutEffect, useRef } from "react";
import { useChecks, usePreferences, useShellActions } from "../app";
import { assistantShortName } from "../lib/assistant";
import type { Draft } from "../lib/drafts";
import { effortName } from "../lib/effort";
import { formatDuration, middleEllipsis, plural } from "../lib/format";
import { draftParsedTitle, draftUrls, prLabel, repositoryOf, sourceFor } from "../lib/pulls";
import { usePullTitles } from "../lib/use_pull_titles";
import { runAgent, type ReviewRun } from "../lib/reviews";
import { Alert, RelativeTime } from "../ui/common";
import { Activity } from "./activity";
import { Chat } from "./chat";
import { Facts } from "./facts";
import { ReportView } from "./report";

function status(run?: ReviewRun) {
    switch (run?.status) {
        case "running":
            return run.started ? (
                <>
                    Started <RelativeTime at={run.started} />
                </>
            ) : (
                "Starting"
            );
        case "queued":
            return "Waiting for a free slot";
        case "stopping":
            return "Stopping…";
        case "done":
            return run.ended ? (
                <>
                    Checked <RelativeTime at={run.ended} />
                </>
            ) : (
                "Checked"
            );
        case "error":
            return "The check didn't finish";
        case "cancelled":
            return "You stopped this check";
        default:
            return "Not checked yet";
    }
}

function Provenance({ draft, run }: { draft: Draft; run?: ReviewRun }) {
    const parts: ReactNode[] = [status(run)];
    if (run) {
        parts.push([runAgent(run), effortName(run.effort)].filter(Boolean).join(" · "));
    }
    if (run?.status === "done" && run.started && run.ended) {
        parts.push(formatDuration(run.ended - run.started));
    }
    const files = run?.report?.sources?.reduce((sum, source) => sum + (source.files ?? 0), 0);
    if (files) {
        parts.push(plural(files, "file", "files"));
    }

    const revision = revisionText(draft, run);
    if (revision) {
        parts.push(revision);
    }

    return (
        <p className="provenance">
            {parts.map((part, index) => (
                <Fragment key={index}>
                    {index > 0 && <span className="provenance-dot">·</span>}
                    <span>{part}</span>
                </Fragment>
            ))}
        </p>
    );
}

/**
 * The code that was checked, as plain text after the facts: "branch @ commit" for one pull
 * request, "3 PRs into master" for several (or "3 PRs" if they go into different branches).
 * Each pull request's branch and commit stay in the tooltip and in the Details tab.
 */
function revisionText(draft: Draft, run?: ReviewRun): ReactNode {
    const urls = draftUrls(draft);
    const pulls = urls.flatMap((url) => {
        const source = sourceFor(run, url);
        return source?.sha ? [{ url, source, sha: source.sha.slice(0, 7) }] : [];
    });
    const [first] = pulls;
    if (!first) {
        return null;
    }
    const title = pulls
        .map(({ url, source, sha }) =>
            [
                urls.length > 1 ? repositoryOf(url) + ": " : "",
                source.headBranch ? `Branch ${source.headBranch} at ${sha}` : `Commit ${sha}`,
                source.branch ? `, into ${source.branch}` : "",
            ].join("")
        )
        .join("\n");
    if (urls.length === 1) {
        return (
            <code className="provenance-revision" title={title}>
                {first.source.headBranch
                    ? `${middleEllipsis(first.source.headBranch)} @ ${first.sha}`
                    : first.sha}
            </code>
        );
    }
    const bases = new Set(pulls.map(({ source }) => source.branch));
    const base = pulls.length === urls.length && bases.size === 1 ? first.source.branch : "";
    return (
        <span title={title}>
            {`${urls.length} PRs`}
            {base && (
                <>
                    {" into "}
                    <code className="provenance-revision">{base}</code>
                </>
            )}
        </span>
    );
}

function Tabs() {
    const { run, tab, setTab } = useChecks();
    const tabs = {
        findings: "Findings",
        chat: "Chat",
        activity: "Activity",
        details: "Details",
    } as const;
    // Reports saved before conversations were kept can't be continued.
    const conversation = run?.report?.conversation;

    return (
        <div
            className="tabs"
            role="tablist"
            aria-label="Check"
            onKeyDown={(event) => {
                if (!["ArrowLeft", "ArrowRight"].includes(event.key)) {
                    return;
                }
                event.preventDefault();
                const choices = Array.from(
                    event.currentTarget.querySelectorAll<HTMLButtonElement>("button:enabled")
                );
                const index = choices.findIndex((button) => button.dataset.tab === tab);
                const next =
                    choices[
                        (index + (event.key === "ArrowRight" ? 1 : -1) + choices.length) %
                            choices.length
                    ];
                next?.click();
                next?.focus();
            }}
        >
            {(Object.keys(tabs) as (keyof typeof tabs)[]).map((key) => (
                <button
                    key={key}
                    className="tab"
                    data-tab={key}
                    id={"tab-" + key}
                    role="tab"
                    aria-selected={tab === key}
                    tabIndex={tab === key ? 0 : -1}
                    disabled={
                        (key === "findings" && !run?.report) || (key === "chat" && !conversation)
                    }
                    title={
                        key === "chat" && run?.report && !conversation
                            ? "Run the check again to chat about it."
                            : undefined
                    }
                    onClick={() => setTab(key)}
                >
                    {tabs[key]}
                </button>
            ))}
        </div>
    );
}

function Content({ draft }: { draft: Draft }) {
    const { run, tab, queue } = useChecks();
    const preferences = usePreferences();
    const { start } = useShellActions();
    if (tab === "findings" && run?.report) {
        return (
            <ReportView
                run={run}
                report={run.report}
                onTriage={(id, choice) => void queue.setTriage(draft, id, choice)}
            />
        );
    }
    if (tab === "chat" && run?.report?.conversation) {
        return <Chat key={run.report.conversation} conversation={run.report.conversation} />;
    }
    if (tab === "details") {
        return <Facts draft={draft} run={run} />;
    }

    const repositories = draftUrls(draft).map((url) => repositoryOf(url).split("/")[1] ?? "");
    return (
        <div className="activity-body" id="activity-body">
            {run ? (
                <Activity run={run} repositories={repositories} />
            ) : (
                <section className="card status-card">
                    <div className="status-text">
                        <h2 className="status-title">Ready when you are</h2>
                        <p className="status-live">
                            {`${assistantShortName(preferences.config.agent)} will read the changes, follow the code they touch and list anything that could break. It usually takes a few minutes.`}
                        </p>
                    </div>
                    <button className="button primary align-start" onClick={() => start(draft)}>
                        Start the review
                    </button>
                </section>
            )}
        </div>
    );
}

export function Detail({ draft }: { draft: Draft }) {
    const { run, queue, selected, tab } = useChecks();
    const { start } = useShellActions();
    // With several pull requests, the main one gives the title and the others are counted.
    const { fetched } = usePullTitles({ primary: draft.primary }, run);
    const parsed = draftParsedTitle({ primary: draft.primary }, run, fetched);
    const title = parsed?.parsed.text ?? prLabel(draft.primary);
    const linked = draftUrls(draft).length - 1;
    const more = linked ? ` and ${linked} linked pull request${linked === 1 ? "" : "s"}` : "";
    const match = /^(.+?)\s*(\([^()]+\))$/.exec(title);
    const limited = run?.error && /rate limit/i.test(run.error) && /github/i.test(run.error);
    // The title, facts and tabs scroll with the result, so a long one gets the whole height.
    // Another tab or check starts at the top again.
    const scroller = useRef<HTMLDivElement>(null);
    useLayoutEffect(() => {
        scroller.current?.scrollTo({ top: 0 });
    }, [tab, selected]);

    return (
        <div className="detail-scroll" ref={scroller}>
            <div className="detail-head">
                {/* One line for the title and one for the facts: the same height for every pull request. */}
                <div className="detail-heading">
                    <h1 className="detail-title" title={(parsed?.raw ?? title) + more}>
                        {match ? (
                            <>
                                {match[1]} <span className="detail-title-aside">{match[2]}</span>
                            </>
                        ) : (
                            title
                        )}
                        {more}
                    </h1>
                    <Provenance draft={draft} run={run} />
                </div>
                <Tabs />
            </div>
            <div
                key={tab}
                className="detail-result"
                tabIndex={-1}
                role="tabpanel"
                aria-labelledby={"tab-" + tab}
            >
                <div className="detail-body">
                    {run?.stopFailed && (
                        <Alert
                            icon="alert"
                            title="Couldn't confirm the stop"
                            text="This check may still be running. Try stopping it again."
                        >
                            <button
                                className="button secondary small"
                                onClick={() => queue.cancel(selected)}
                            >
                                Retry stop
                            </button>
                        </Alert>
                    )}
                    {run?.error && (
                        <Alert
                            icon={limited ? "clock" : "alert"}
                            title={
                                limited ? "GitHub rate limit reached" : "The check didn't finish"
                            }
                            text={
                                limited
                                    ? "Try again later, or sign in with the GitHub CLI (gh auth login) to raise the limit."
                                    : run.error
                            }
                        >
                            <button className="button secondary small" onClick={() => start(draft)}>
                                Try again
                            </button>
                        </Alert>
                    )}
                    <Content draft={draft} />
                </div>
            </div>
        </div>
    );
}
