import { useLayoutEffect, useRef, useState } from "react";
import {
    countCalls,
    currentActivity,
    elapsed,
    logGroups,
    plainMessage,
    progress,
    startOf,
    stepNames,
    toolCall,
} from "../lib/activity";
import { clockFormat, formatDuration, plural, timeFormat } from "../lib/format";
import { type JournalEntry, type ReviewRun, stages } from "../lib/reviews";
import { currentStage } from "../lib/status";
import { Archive } from "../ui/common";
import { useClock } from "../lib/hooks";
import { Icon } from "../ui/icon";

interface Props {
    run: ReviewRun;
    repositories: string[];
}

function Stepper({ run }: { run: ReviewRun }) {
    const active = currentStage(run);
    const start = startOf(run);
    const running = run.status === "running";

    return (
        <ol className="stepper" aria-label="Steps of the check">
            {stages.map(([id, label], index) => {
                const at = run.entries.find((entry) => entry.stage === id)?.at;
                const failed = index === Math.max(active, 0) && run.status === "error";
                const current = index === active && running;
                const done =
                    run.status === "done" ||
                    index < active ||
                    (index === active && !!run.ended && !running && !failed);
                const state = failed
                    ? "stopped"
                    : current
                      ? "in progress"
                      : done
                        ? "done"
                        : "not started";
                const note = failed
                    ? "Stopped here"
                    : current
                      ? "Now"
                      : done && at !== undefined && start !== undefined
                        ? elapsed(at - start)
                        : running && index === active + 1
                          ? "Next"
                          : running && index === stages.length - 1
                            ? "Last"
                            : "";

                return (
                    <li
                        key={id}
                        className="stepper-step"
                        data-step={
                            failed ? "error" : current ? "active" : done ? "done" : "pending"
                        }
                        aria-current={current ? "step" : undefined}
                    >
                        <span className="stepper-dot" aria-hidden="true">
                            {failed ? "!" : done ? <Icon name="check" /> : index + 1}
                        </span>
                        <span className="stepper-label">{stepNames[id] ?? label}</span>
                        <span className="visually-hidden">, {state}</span>
                        <span className="stepper-note">{note}</span>
                    </li>
                );
            })}
        </ol>
    );
}

function Timing({ run }: { run: ReviewRun }) {
    const running = run.status === "running";
    const now = useClock(running ? 1000 : undefined);
    if (!run.started || (!running && !(run.status === "done" && run.ended))) {
        return null;
    }

    return (
        <p className="status-timing">
            {running ? "Running for " : "Took "}
            <time className="timer">{formatDuration((run.ended ?? now) - run.started)}</time>
            {run.ended ? " · finished at " + clockFormat.format(run.ended) : null}
        </p>
    );
}

function LogText({ message }: { message: string }) {
    const call = toolCall(message);
    const search = call?.verb === "search";
    return (
        <span className="log-text">
            {call ? (
                <>
                    {search ? "Search " : "Read "}
                    {call.target ? (
                        <code>{call.target}</code>
                    ) : (
                        <span className="quiet">{search ? "the code" : "a file"}</span>
                    )}
                </>
            ) : (
                message
            )}
        </span>
    );
}

// Several events can share a timestamp. Number them in arrival order so prepending
// a row in the UI doesn't change the keys of the rows already on screen.
function entryKeys(entries: readonly JournalEntry[]) {
    const counts = new Map<number, number>();
    const keys = new Map<JournalEntry, string>();
    for (const entry of entries) {
        const index = counts.get(entry.at) ?? 0;
        keys.set(entry, `${entry.at}:${index}`);
        counts.set(entry.at, index + 1);
    }
    return keys;
}

function useLogList() {
    const list = useRef<HTMLOListElement>(null);
    const first = useRef<Element | null>(null);

    useLayoutEffect(() => {
        const previous = first.current;
        const current = list.current?.firstElementChild ?? null;
        first.current = current;
        // Opening a tab or replacing a live summary shouldn't replay the log.
        if (!previous || previous === current || previous.parentElement !== list.current) {
            return;
        }
        if (matchMedia("(prefers-reduced-motion: reduce)").matches) {
            return;
        }

        // Each new row makes room for itself, even when it wraps or arrives mid-animation.
        for (let row = current; row && row !== previous; row = row.nextElementSibling) {
            const height = row.getBoundingClientRect().height;
            row.animate(
                [
                    { marginTop: `-${height}px`, opacity: 0 },
                    { marginTop: "0px", opacity: 1 },
                ],
                { duration: 260, easing: "cubic-bezier(.22, 1, .36, 1)" }
            );
        }
    });

    return list;
}

function Log({ entries }: { entries: readonly JournalEntry[] }) {
    const list = useLogList();
    const keys = entryKeys(entries);
    return (
        <ol className="log-list" ref={list}>
            {logGroups(entries).map((group) => {
                const newest = group[0]!;
                const oldest = group.at(-1)!;
                const time = <time>{timeFormat.format(newest.at)}</time>;
                const key = keys.get(oldest);
                if (group.length === 1) {
                    return (
                        <li className="log-line" key={key}>
                            {time}
                            <Icon name="dot" className="log-icon" />
                            <LogText message={newest.message} />
                            <span className="log-duration" />
                        </li>
                    );
                }

                const { reads, searches } = countCalls(group);
                const counts = [
                    searches && plural(searches, "search", "searches"),
                    reads && plural(reads, "file read", "files read"),
                ];
                return (
                    <li key={key}>
                        <details className="log-group">
                            <summary>
                                {time}
                                <Icon name="chevron" className="log-icon" />
                                <span className="log-text">
                                    {counts.filter(Boolean).join(" · ")}
                                </span>
                                <span className="log-duration">
                                    {formatDuration(newest.at - oldest.at)}
                                </span>
                            </summary>
                            <ol className="log-children">
                                {group.map((entry) => (
                                    <li className="log-line" key={keys.get(entry)}>
                                        <time>{timeFormat.format(entry.at)}</time>
                                        <LogText message={entry.message} />
                                    </li>
                                ))}
                            </ol>
                        </details>
                    </li>
                );
            })}
        </ol>
    );
}

function Timeline({ run, repositories }: Props) {
    const list = useLogList();
    const running = run.status === "running";
    const last = run.entries.at(-1);
    if (!last) {
        const empty =
            run.status === "queued"
                ? "Nothing yet. The check starts when a slot is free."
                : running
                  ? "Getting started. Steps will appear here."
                  : "No activity was saved with this report.";
        return <p className="activity-empty">{empty}</p>;
    }

    const start = startOf(run) ?? last.at;
    const keys = entryKeys(run.entries);
    const entries = run.entries.filter((entry) => !toolCall(entry.message)).reverse();
    if (running && toolCall(last.message)) {
        const { reads, searches } = countCalls(run.entries);
        const counts = [
            reads && plural(reads, "file read", "files read"),
            searches && plural(searches, "search", "searches"),
        ]
            .filter(Boolean)
            .join(" · ");
        entries.unshift({
            ...last,
            message: `${currentActivity(run, repositories)} (${counts} so far)`,
        });
    }

    return (
        <ol className="timeline" ref={list}>
            {entries.map((entry, index) => (
                <li
                    key={keys.get(entry) ?? "live-tools"}
                    className="timeline-row"
                    aria-current={running && index === 0 ? "step" : undefined}
                >
                    <span className="timeline-time">{elapsed(entry.at - start)}</span>
                    <span className="timeline-text">
                        {plainMessage(entry.message, repositories)}
                    </span>
                    <span className="timeline-stage">{stepNames[entry.stage]}</span>
                </li>
            ))}
        </ol>
    );
}

export function Activity({ run, repositories }: Props) {
    const [open, setOpen] = useState(false);
    const [eyebrow, title, live] = progress(run, repositories);
    const ongoing = run.status === "running" || run.status === "queued";
    const log = <Log entries={run.entries} />;

    return (
        <>
            <section className="card status-card">
                <div className="status-head">
                    <div className="status-text">
                        <p className="status-eyebrow">{eyebrow}</p>
                        <h2 className="status-title">{title}</h2>
                        <p className="status-live" aria-live="polite">
                            {live}
                        </p>
                        <Timing run={run} />
                    </div>
                </div>
                <Stepper run={run} />
                {ongoing && (
                    <p className="step-away">
                        <Icon name="bell" />
                        Feel free to step away. The findings will appear here as soon as they're
                        ready.
                    </p>
                )}
            </section>
            <section className="activity">
                <div className="activity-head">
                    <h2 className="section-title">
                        {open
                            ? "Technical log"
                            : ongoing
                              ? "What happened so far"
                              : "What happened"}
                    </h2>
                    {/* One list at a time: the summary of the steps, or every line of the log. */}
                    {run.entries.length > 0 && (
                        <button
                            className="link-button"
                            aria-pressed={open}
                            aria-controls="technical-log"
                            onClick={() => setOpen(!open)}
                        >
                            {open ? "Show the summary" : "Show the technical log"}
                        </button>
                    )}
                </div>
                {!open && <Timeline run={run} repositories={repositories} />}
                <div className="technical-log" id="technical-log" hidden={!open}>
                    {open &&
                        (run.report && run.report.language !== "en" ? (
                            <Archive
                                message="This log was saved with an earlier report."
                                label="Show the original log"
                            >
                                {log}
                            </Archive>
                        ) : (
                            log
                        ))}
                </div>
            </section>
        </>
    );
}
