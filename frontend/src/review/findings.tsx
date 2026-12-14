import { useRef, useState } from "react";
import type { Finding } from "../../bindings/obvizard/internal/review";
import { useApp } from "../app";
import { highlight } from "../lib/highlight";
import { openGitHub } from "../lib/pulls";
import { reviewComment } from "../lib/report";
import { kindLabels, severityLabels, severityOf, severityTones } from "../lib/status";
import { Pill } from "../ui/common";
import { Icon } from "../ui/icon";
import { isTyping, useShortcut } from "../lib/hooks";

function Excerpt({ finding }: { finding: Finding }) {
    if (!finding.excerpt?.length) {
        return (
            <p className="code-missing">
                {finding.path}:{finding.line}
            </p>
        );
    }

    return (
        <div
            className="code-viewport"
            tabIndex={0}
            role="region"
            aria-label={`Code excerpt from ${finding.path}`}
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
                                {line.kind === "added" ? "+" : line.kind === "removed" ? "−" : ""}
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
    );
}

interface CardProps {
    finding: Finding;
    number: number;
    open: boolean;
    active: boolean;
    onToggle: () => void;
    onCopy: () => void;
    onSelect: () => void;
}

function FindingCard({ finding, number, open, active, onToggle, onCopy, onSelect }: CardProps) {
    const id = "finding-" + number;
    const cardProps = {
        className: "finding-card",
        "data-open": open,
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
    const inDiff = finding.inDiff || !finding.kind;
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
                                {level && (
                                    <span
                                        className="finding-severity"
                                        data-tone={severityTones[level]}
                                    >
                                        {severityLabels[level]}
                                    </span>
                                )}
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
                {/* One filled violet button per screen, "Check again": these are outlined. */}
                <div className="finding-actions">
                    <button
                        className="button secondary small"
                        aria-keyshortcuts="C"
                        onClick={onCopy}
                    >
                        <Icon name="copy" />
                        Copy as PR comment
                    </button>
                    <button
                        className="button secondary small"
                        onClick={() => openGitHub(finding.pullRequest, inDiff)}
                    >
                        <Icon name="external" />
                        {inDiff ? "Open on GitHub" : "Open the pull request"}
                    </button>
                </div>
            </div>
        </article>
    );
}

export function Findings({ points, multiple }: { points: Finding[]; multiple: boolean }) {
    const { copy, settings } = useApp();
    const [openIndex, setOpenIndex] = useState<number | null>(0);
    const [selected, setSelected] = useState(0);
    const list = useRef<HTMLDivElement>(null);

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
        if (key === "c") {
            const point = points[selected];
            if (point) {
                event.preventDefault();
                void copy(reviewComment(point, multiple));
            }
        } else if (key === "z" || key === "a") {
            // Z goes to the next finding, A to the previous one (the letters, whatever the layout).
            const cards = Array.from(list.current!.querySelectorAll<HTMLElement>("article"));
            const index = selected + (key === "z" ? 1 : -1);
            const card = cards[index];
            if (card) {
                event.preventDefault();
                setOpenIndex(index);
                card.focus({ preventScroll: true });
                // Folding the previous finding can move the new one above the viewport.
                requestAnimationFrame(() => {
                    if (document.activeElement === card) {
                        card.scrollIntoView({ block: "nearest", behavior: "smooth" });
                    }
                });
            }
        }
    });

    return (
        <section className="report-section">
            <div className="section-head">
                <h2 className="section-title">
                    Things to look at <span className="section-count">{points.length}</span>
                </h2>
                <p className="shortcut-legend" aria-hidden="true">
                    <kbd className="kbd">A</kbd>
                    <kbd className="kbd">Z</kbd>
                    <span>previous / next</span>
                    <kbd className="kbd">C</kbd>
                    <span>copy as comment</span>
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
                        onToggle={() => setOpenIndex(openIndex === index ? null : index)}
                        onSelect={() => setSelected(index)}
                        onCopy={() => copy(reviewComment(finding, multiple))}
                    />
                ))}
            </div>
        </section>
    );
}
