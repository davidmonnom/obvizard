import { useRef, useState } from "react";
import type { Finding } from "../../bindings/obvizard/internal/review";
import { useFeedback, useShell } from "../app";
import { highlight } from "../lib/highlight";
import { findingLink, openFinding } from "../lib/pulls";
import { Markdown } from "./markdown";
import { reviewComment } from "../lib/report";
import { kindLabels, severityLabels, severityOf, severityTones } from "../lib/status";
import { findingId, type Triage, triageLabels } from "../lib/triage";
import { Pill } from "../ui/common";
import { Icon } from "../ui/icon";
import { isTyping, useShortcut } from "../lib/hooks";

function Excerpt({ finding }: { finding: Finding }) {
    const { copy } = useFeedback();
    const level = severityOf(finding);
    const tone = level ? severityTones[level] : undefined;
    if (!finding.excerpt?.length) {
        return (
            <p className="code-missing">
                {finding.path}:{finding.line}
            </p>
        );
    }

    // The whole path, with its repository when several are checked: the card's header only has
    // room for the file's name.
    const file = [finding.repository, finding.path].filter(Boolean).join("/");
    return (
        <div className="code-block">
            {/* What is copied is the path inside the repository, as an editor or Git expects it. */}
            <button
                type="button"
                className="code-file"
                title="Copy the path in the repository"
                aria-label={`Copy the path ${finding.path}`}
                onClick={() => void copy(finding.path)}
            >
                <span>{file}</span>
                <Icon name="copy" size={12} />
            </button>
            <div
                className="code-viewport"
                data-tone={tone}
                tabIndex={0}
                role="region"
                aria-label={`Code excerpt from ${file}`}
            >
                <ol className="code-lines">
                    {finding.excerpt.map((line, index) => {
                        const markup = highlight(finding.path, line.text);
                        const anchor = line.kind !== "removed" && line.line === finding.line;
                        return (
                            <li
                                key={index}
                                className="code-line"
                                data-kind={line.kind}
                                data-anchor={anchor || undefined}
                            >
                                <span className="code-number">{line.line}</span>
                                <span className="code-marker">
                                    {line.kind === "added"
                                        ? "+"
                                        : line.kind === "removed"
                                          ? "−"
                                          : ""}
                                </span>
                                {markup ? (
                                    <code dangerouslySetInnerHTML={markup} />
                                ) : (
                                    <code>{line.text}</code>
                                )}
                            </li>
                        );
                    })}
                </ol>
            </div>
        </div>
    );
}

interface CardProps {
    finding: Finding;
    number: number;
    open: boolean;
    active: boolean;
    /** What the person decided about it, if anything. */
    triage?: Triage;
    /** Reported for the first time by this check. */
    fresh: boolean;
    onToggle: () => void;
    onCopy: () => void;
    /** Copies the suggested comment alone. */
    onCopyComment: () => void;
    onSelect: () => void;
    onTriage: (choice: Triage | undefined) => void;
}

/** Marks a finding as dealt with, or undoes it. Outlined: "Check again" stays the one filled button. */
function TriageActions({
    triage,
    onTriage,
}: {
    triage?: Triage;
    onTriage: (choice: Triage | undefined) => void;
}) {
    if (triage) {
        return (
            <div className="finding-triage-actions">
                <span className="finding-triage-state" role="status">
                    <Icon name="check" size={16} />
                    {triageLabels[triage]}
                </span>
                <button className="text-button" onClick={() => onTriage(undefined)}>
                    Undo
                </button>
            </div>
        );
    }
    return (
        <div className="finding-triage-actions">
            <button
                className="button secondary small"
                aria-keyshortcuts="H"
                title="Mark as handled (H)"
                onClick={() => onTriage("handled")}
            >
                <Icon name="check" />
                Mark as handled
            </button>
            <button
                className="text-button"
                title="The assistant got this one wrong"
                onClick={() => onTriage("dismissed")}
            >
                Not an issue
            </button>
        </div>
    );
}

function FindingCard({
    finding,
    number,
    open,
    active,
    triage,
    fresh,
    onToggle,
    onCopy,
    onCopyComment,
    onSelect,
    onTriage,
}: CardProps) {
    const id = "finding-" + number;
    const cardProps = {
        className: "finding-card",
        "data-open": open,
        "data-triage": triage,
        "aria-current": active || undefined,
        "aria-labelledby": id + "-title",
        tabIndex: -1,
        onFocus: onSelect,
        // WebKit can leave focus outside a button when it is clicked.
        onPointerDown: onSelect,
    };
    const level = severityOf(finding);
    const kind = finding.kind && kindLabels[finding.kind];
    const location = [finding.repository, finding.path].filter(Boolean).join("/");
    const link = findingLink(finding);
    const file = (
        <code className="finding-file" title={location + ":" + finding.line}>
            {finding.path.split("/").at(-1)}:{finding.line}
        </code>
    );
    const numberLabel = (
        <span className="finding-number" aria-label={"Point " + number}>
            {number}
        </span>
    );

    // Opening or folding swaps the button: focus follows to the one that undoes it.
    const toggle = (target: string) => {
        onToggle();
        requestAnimationFrame(() => document.getElementById(target)?.focus());
    };

    // Folded, the whole card is one button: severity first (a coloured dot), then the title.
    if (!open) {
        return (
            <article {...cardProps}>
                <h3 className="finding-heading">
                    <button
                        id={id + "-open"}
                        className="finding-summary"
                        aria-expanded="false"
                        aria-controls={id + "-details"}
                        onClick={() => toggle(id + "-fold")}
                    >
                        {numberLabel}
                        <span className="finding-summary-text">
                            <span className="finding-summary-title" id={id + "-title"}>
                                {finding.title}
                            </span>
                            <span className="finding-summary-meta">
                                {triage ? (
                                    <span className="finding-triage">
                                        <Icon name="check" size={14} />
                                        {triageLabels[triage]}
                                    </span>
                                ) : (
                                    level && (
                                        <span
                                            className="finding-severity"
                                            data-tone={severityTones[level]}
                                        >
                                            {severityLabels[level]}
                                        </span>
                                    )
                                )}
                                {fresh && <span className="finding-new">New</span>}
                                {kind && <span>{kind}</span>}
                                {file}
                            </span>
                        </span>
                        <Icon name="chevronDown" size={18} className="finding-chevron" />
                    </button>
                </h3>
            </article>
        );
    }

    return (
        <article {...cardProps}>
            <div className="finding-meta">
                {numberLabel}
                {level && <Pill tone={severityTones[level]}>{severityLabels[level]}</Pill>}
                {fresh && <span className="finding-new">New</span>}
                <span className="finding-meta-text">
                    {kind && <span>{kind}</span>}
                    {file}
                </span>
                <button
                    id={id + "-fold"}
                    className="icon-button finding-fold"
                    aria-label="Hide details"
                    title="Hide details"
                    aria-controls={id + "-details"}
                    aria-expanded="true"
                    onClick={() => toggle(id + "-open")}
                >
                    <Icon name="chevronDown" size={18} />
                </button>
            </div>
            <h3 className="finding-title" id={id + "-title"}>
                {finding.title}
            </h3>
            <div className="finding-body" id={id + "-details"}>
                <div className="finding-columns">
                    <div>
                        <h4>What happens</h4>
                        <p>{finding.scenario}</p>
                    </div>
                    <div>
                        <h4>Why it matters</h4>
                        <p>{finding.impact}</p>
                    </div>
                </div>
                <Excerpt finding={finding} />
                {finding.suggestedComment && (
                    <section className="finding-comment" aria-labelledby={id + "-comment"}>
                        <div className="finding-comment-head">
                            <h4 id={id + "-comment"}>Suggested comment</h4>
                            <button
                                className="text-button finding-comment-copy"
                                title="Copy only this comment, to post it on the pull request"
                                onClick={onCopyComment}
                            >
                                <Icon name="copy" size={14} />
                                Copy comment
                            </button>
                        </div>
                        <div className="finding-comment-text">
                            <Markdown text={finding.suggestedComment} />
                        </div>
                    </section>
                )}
                {/* One filled violet button per screen, "Check again": these are outlined. */}
                {/* One labelled action per finding, dealing with it; copying and opening are tools. */}
                <div className="finding-actions">
                    <TriageActions triage={triage} onTriage={onTriage} />
                    <span className="finding-tools">
                        <button
                            className="icon-button"
                            aria-label="Copy the whole finding"
                            title="Copy the whole finding (C)"
                            aria-keyshortcuts="C"
                            onClick={onCopy}
                        >
                            <Icon name="copy" />
                        </button>
                        <button
                            className="icon-button"
                            aria-label={link.label}
                            title={link.label}
                            disabled={!link.url}
                            onClick={() => void openFinding(finding)}
                        >
                            <Icon name="external" />
                        </button>
                    </span>
                </div>
            </div>
        </article>
    );
}

export function Findings({
    points,
    multiple,
    triage,
    added,
    onTriage,
}: {
    points: Finding[];
    multiple: boolean;
    triage?: Record<string, Triage>;
    /** Ids of the findings new since the previous check. */
    added?: Set<string>;
    onTriage: (id: string, choice: Triage | undefined) => void;
}) {
    const { copy } = useFeedback();
    const { settings } = useShell();
    const [openIndex, setOpenIndex] = useState<number | null>(0);
    const [selected, setSelected] = useState(0);
    const list = useRef<HTMLDivElement>(null);
    const choiceOf = (finding: Finding) => triage?.[findingId(finding)];
    const remaining = points.filter((finding) => !choiceOf(finding)).length;

    /** Moves to a finding: opens it, selects it and brings it into view. */
    function go(index: number) {
        const card = list.current?.querySelectorAll<HTMLElement>("article")[index];
        if (!card) {
            return;
        }
        setOpenIndex(index);
        setSelected(index);
        card.focus({ preventScroll: true });
        // Folding the previous finding can move the new one above the viewport.
        requestAnimationFrame(() => {
            if (document.activeElement === card) {
                card.scrollIntoView({ block: "nearest", behavior: "smooth" });
            }
        });
    }

    /** Once a finding is dealt with, the next open one follows, so a review is a single pass. */
    function decide(index: number, choice: Triage | undefined) {
        const finding = points[index];
        if (!finding) {
            return;
        }
        onTriage(findingId(finding), choice);
        if (!choice) {
            return;
        }
        const next = points.findIndex((point, at) => at > index && !choiceOf(point));
        if (next >= 0) {
            requestAnimationFrame(() => go(next));
        } else {
            setOpenIndex(null);
        }
    }

    useShortcut((event) => {
        if (
            settings ||
            isTyping(event) ||
            event.altKey ||
            event.ctrlKey ||
            event.metaKey ||
            document.querySelector("dialog[open]")
        ) {
            return;
        }
        const key = event.key.toLowerCase();
        if (key === "h" && points[selected]) {
            event.preventDefault();
            decide(selected, choiceOf(points[selected]) ? undefined : "handled");
        } else if (key === "c") {
            const point = points[selected];
            if (point) {
                event.preventDefault();
                void copy(reviewComment(point, multiple));
            }
        } else if (key === "z" || key === "a") {
            // Z goes to the next finding, A to the previous one (the letters, whatever the layout).
            const index = selected + (key === "z" ? 1 : -1);
            if (index >= 0 && index < points.length) {
                event.preventDefault();
                go(index);
            }
        }
    });

    return (
        <section className="report-section">
            <div className="section-head">
                <h2 className="section-title">
                    Things to look at <span className="section-count">{remaining}</span>
                    {remaining < points.length && (
                        <span className="section-aside">
                            {points.length - remaining} dealt with
                        </span>
                    )}
                </h2>
                <p className="shortcut-legend" aria-hidden="true">
                    <kbd className="kbd">A</kbd>
                    <kbd className="kbd">Z</kbd>
                    <span>previous / next</span>
                    <kbd className="kbd">C</kbd>
                    <span>copy finding</span>
                    <kbd className="kbd">H</kbd>
                    <span>handled</span>
                    <kbd className="kbd">R</kbd>
                    <span>raw output</span>
                </p>
            </div>
            <div className="finding-cards" ref={list}>
                {points.map((finding, index) => (
                    <FindingCard
                        key={index}
                        finding={finding}
                        number={index + 1}
                        open={openIndex === index}
                        active={selected === index}
                        triage={choiceOf(finding)}
                        fresh={added?.has(findingId(finding)) ?? false}
                        onToggle={() => setOpenIndex(openIndex === index ? null : index)}
                        onSelect={() => setSelected(index)}
                        onCopy={() => copy(reviewComment(finding, multiple))}
                        onCopyComment={() => copy(finding.suggestedComment ?? "")}
                        onTriage={(choice) => decide(index, choice)}
                    />
                ))}
            </div>
        </section>
    );
}
