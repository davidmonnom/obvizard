import { Fragment, useEffect, useRef, useState } from "react";
import type { Report } from "../../bindings/obvizard/internal/review";
import { useShell, useVersion } from "../app";
import { dateTime } from "../lib/format";
import { isTyping, useShortcut } from "../lib/hooks";
import { readableLinks } from "../lib/pulls";
import { limitations, ordered } from "../lib/report";
import { countBySeverity, verdictOf } from "../lib/status";
import { type Changes, changesSince, openFindings, type Triage } from "../lib/triage";
import { runAgent, type ReviewRun } from "../lib/reviews";
import { Pill, Archive } from "../ui/common";
import { Icon } from "../ui/icon";
import { Findings } from "./findings";
import { Markdown } from "./markdown";

/**
 * The assistant's summary, in Markdown and folded to three lines: the findings below are what people
 * act on, so a long summary mustn't push them out of view.
 */
function Summary({ text }: { text: string }) {
    const body = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [long, setLong] = useState(false);

    // The observer reports the size once it starts watching, then on every resize.
    useEffect(() => {
        const element = body.current;
        if (!element || open) {
            return;
        }
        const observer = new ResizeObserver(() =>
            setLong(element.scrollHeight > element.clientHeight + 1)
        );
        observer.observe(element);
        return () => observer.disconnect();
    }, [open, text]);

    return (
        <>
            <div
                className="verdict-summary"
                id="verdict-summary"
                ref={body}
                data-open={open}
                data-long={long || undefined}
            >
                <Markdown text={readableLinks(text.trim())} />
            </div>
            {(long || open) && (
                <button
                    className="link-button verdict-more"
                    aria-expanded={open}
                    aria-controls="verdict-summary"
                    onClick={() => setOpen(!open)}
                >
                    {open ? "Show less" : "Show the whole summary"}
                </button>
            )}
        </>
    );
}

/** What changed since the previous check of the same pull request. */
function SinceLastCheck({ changes }: { changes: Changes }) {
    const [open, setOpen] = useState(false);
    const parts = [
        changes.fixed.length && `${changes.fixed.length} no longer reported`,
        changes.added.size && `${changes.added.size} new`,
        changes.kept && `${changes.kept} still there`,
    ].filter(Boolean);
    if (!parts.length) {
        return null;
    }

    return (
        <div className="verdict-changes">
            <p>
                <Icon name="rerun" size={16} className="verdict-changes-icon" />
                <span>
                    <span className="verdict-changes-lead">Since the last check:</span>{" "}
                    {parts.join(" · ")}
                </span>
                {changes.fixed.length > 0 && (
                    <button
                        className="link-button"
                        aria-expanded={open}
                        aria-controls="fixed-findings"
                        onClick={() => setOpen(!open)}
                    >
                        {open ? "Hide" : "Show what's gone"}
                    </button>
                )}
            </p>
            {open && (
                <ul className="fixed-findings" id="fixed-findings">
                    {changes.fixed.map((past) => (
                        <li key={past.id}>
                            <Icon name="check" size={16} className="fixed-icon" />
                            <span>
                                {past.title}{" "}
                                <code
                                    title={[past.repository, past.path].filter(Boolean).join("/")}
                                >
                                    {past.path.split("/").at(-1)}
                                </code>
                            </span>
                        </li>
                    ))}
                </ul>
            )}
        </div>
    );
}

function Verdict({
    report,
    missing,
    triage,
    changes,
}: {
    report: Report;
    missing: number;
    triage?: Record<string, Triage>;
    changes?: Changes;
}) {
    const { tone, heading } = verdictOf(report);
    const findings = report.findings ?? [];
    // The heading keeps the assistant's verdict; the badges count what is still to do.
    const counts = countBySeverity(openFindings(findings, triage));
    const dealt = findings.length - openFindings(findings, triage).length;
    const label = tone === "high" ? "Not ready" : tone === "ok" ? "Ready" : "Needs review";

    return (
        <section className="verdict" aria-labelledby="verdict-title">
            <div className="verdict-text">
                <h2 className="verdict-title" id="verdict-title" data-tone={tone}>
                    <Icon
                        name={tone === "ok" ? "checkCircle" : "alert"}
                        className="verdict-icon"
                        size={20}
                        label={label}
                    />
                    <span>{heading}</span>
                </h2>
                <Summary text={report.summary} />
                <div className="verdict-counts">
                    {counts.high > 0 ? (
                        <Pill tone="high">{counts.high} to fix</Pill>
                    ) : (
                        !missing && <Pill tone="ok">Nothing blocking</Pill>
                    )}
                    {counts.medium > 0 && <Pill tone="med">{counts.medium} to look at</Pill>}
                    {dealt > 0 && <Pill tone="soft">{dealt} dealt with</Pill>}
                    {missing > 0 && <Pill tone="neutral">{missing} not checked</Pill>}
                </div>
                {changes && <SinceLastCheck changes={changes} />}
            </div>
        </section>
    );
}

/**
 * The assistant's result as it gave it, before Obvizard verified the findings and laid them out:
 * what it wrote in its own words, in Markdown, or its structured answer when it wrote nothing else.
 */
function RawResult({ raw }: { raw?: string }) {
    if (!raw) {
        return (
            <p className="quiet">
                What the assistant wrote wasn't kept with this report. Check again to see it.
            </p>
        );
    }
    let structured = false;
    try {
        structured = typeof JSON.parse(raw) === "object";
    } catch {
        // Words, not a structured answer.
    }
    return structured ? (
        <pre
            className="report-raw"
            tabIndex={0}
            role="region"
            aria-label="The assistant's structured answer"
        >
            <code>{raw}</code>
        </pre>
    ) : (
        <div className="report-raw-text">
            <Markdown text={raw} />
        </div>
    );
}

export function ReportView({
    run,
    report,
    onTriage,
}: {
    run: ReviewRun;
    report: Report;
    onTriage: (id: string, choice: Triage | undefined) => void;
}) {
    const version = useVersion();
    const { settings } = useShell();
    // R switches the whole report to what the assistant wrote, and back.
    const [raw, setRaw] = useState(false);
    useShortcut((event) => {
        if (
            event.key.toLowerCase() !== "r" ||
            settings ||
            isTyping(event) ||
            event.altKey ||
            event.ctrlKey ||
            event.metaKey ||
            document.querySelector("dialog[open]")
        ) {
            return;
        }
        event.preventDefault();
        setRaw(!raw);
    });
    const reasons = limitations(report);
    const points = ordered(report);
    const changes = changesSince(run.previous, report.findings ?? []);
    const parts = [
        version ? `Generated by Obvizard v${version}` : "Generated by Obvizard",
        report.instructions?.name ? `Guidelines: ${report.instructions.name}` : "",
        run.ended ? dateTime(run.ended) : "",
    ].filter(Boolean);

    const footer = (
        <footer className="report-footer">
            {parts.map((part, index) => (
                <Fragment key={part}>
                    {index > 0 && <span className="provenance-dot">·</span>}
                    <span>{part}</span>
                </Fragment>
            ))}
            <button
                className="text-button report-raw-toggle"
                aria-pressed={raw}
                aria-keyshortcuts="R"
                title={raw ? "Back to the report (R)" : "Show what the assistant wrote (R)"}
                onClick={() => setRaw(!raw)}
            >
                {raw ? "Back to the report" : "Raw output"}
            </button>
        </footer>
    );

    if (raw) {
        return (
            <div className="report">
                <section className="report-section">
                    <div className="section-head">
                        <h2 className="section-title">What {runAgent(run)} wrote</h2>
                        <p className="shortcut-legend" aria-hidden="true">
                            <kbd className="kbd">R</kbd>
                            <span>back to the report</span>
                        </p>
                    </div>
                    <RawResult raw={report.raw} />
                </section>
                {footer}
            </div>
        );
    }

    const page = (
        <div className="report">
            <Verdict
                report={report}
                missing={reasons.reduce((sum, item) => sum + item.count, 0)}
                triage={run.triage}
                changes={changes}
            />
            {points.length > 0 && (
                <Findings
                    points={points}
                    multiple={(report.sources?.length ?? 0) > 1}
                    triage={run.triage}
                    added={changes?.added}
                    onTriage={onTriage}
                />
            )}
            {reasons.length > 0 && (
                <section className="report-section">
                    <h2 className="section-title">
                        What we couldn't check{" "}
                        <span className="section-count">{reasons.length}</span>
                    </h2>
                    <ul className="limits-card">
                        {reasons.map(({ location, message }, index) => (
                            <li className="limit" key={index}>
                                <span className="limit-icon" aria-hidden="true">
                                    <Icon name="monitor" size={20} />
                                </span>
                                <p>
                                    {location && (
                                        <>
                                            <code>{location}</code>{" "}
                                        </>
                                    )}
                                    {readableLinks(message)}
                                </p>
                            </li>
                        ))}
                    </ul>
                </section>
            )}
            {footer}
        </div>
    );

    if (report.language === "en") {
        return page;
    }

    return (
        <Archive
            message="This report was written before Obvizard switched to English. Check again to get an English report."
            label="Show the original report"
        >
            {page}
        </Archive>
    );
}
