import type { ReactNode } from "react";
import type { Usage } from "../../bindings/obvizard/internal/review";
import { useChecks } from "../app";
import {
    compactCount,
    compareWithOthers,
    describeConsumption,
    isConsumption,
    relativeChange,
    tokensOf,
    type Group,
} from "../lib/consumption";
import type { Draft } from "../lib/drafts";
import { plural } from "../lib/format";
import { draftUrls, openGitHub, prLabel, sourceFor } from "../lib/pulls";
import type { ReviewRun } from "../lib/reviews";
import { chosenSkillNames } from "../lib/skills";
import { Icon } from "../ui/icon";

function Fact({ label, children }: { label: string; children: ReactNode }) {
    return (
        <div className="fact">
            <dt>{label}</dt>
            <dd>{children}</dd>
        </div>
    );
}

export function Facts({ draft, run }: { draft: Draft; run?: ReviewRun }) {
    const report = run?.report;
    const other = report?.sources?.filter((source) => !source.pullUrl);
    const instructions = report?.instructions;
    const skills = report?.skills;

    return (
        <div className="card facts">
            {draftUrls(draft).map((url) => {
                const source = sourceFor(run, url);
                const label = prLabel(url);
                return (
                    <section className="facts-section" key={url}>
                        <div className="facts-header">
                            <h3>
                                <Icon name="pull" />
                                {label}
                            </h3>
                            <button
                                className="text-button"
                                aria-label={"Open on GitHub: " + label}
                                onClick={() => openGitHub(url)}
                            >
                                Open on GitHub <Icon name="external" />
                            </button>
                        </div>
                        {source && (
                            <dl>
                                {source.title && <Fact label="Title">{source.title}</Fact>}
                                {source.headBranch && (
                                    <Fact label="Branch">
                                        <code>{source.headBranch}</code>
                                    </Fact>
                                )}
                                {source.branch && (
                                    <Fact label="Into">
                                        <code>{source.branch}</code>
                                    </Fact>
                                )}
                                {source.sha && (
                                    <Fact label="Version checked">
                                        <code>{source.sha}</code>
                                    </Fact>
                                )}
                                {!!source.files && (
                                    <Fact label="Changes">
                                        {`${plural(source.files, "file", "files")}, `}
                                        <span className="addition">
                                            {`${source.additions ?? 0} lines added`}
                                        </span>
                                        ,{" "}
                                        <span className="deletion">
                                            {`${source.deletions ?? 0} removed`}
                                        </span>
                                    </Fact>
                                )}
                            </dl>
                        )}
                    </section>
                );
            })}
            {!!other?.length && (
                <dl className="facts-section">
                    {other.map((source) => (
                        <Fact
                            key={source.repository}
                            label={source.repository + " (no pull request)"}
                        >
                            <code>{source.sha}</code>
                        </Fact>
                    ))}
                </dl>
            )}
            {instructions && (
                <section className="facts-section">
                    <h3>Check</h3>
                    <dl>
                        <Fact label="Read by">{report?.agent ?? "Claude Code"}</Fact>
                        <Fact label="Guidelines used">
                            {`${instructions.name} · `}
                            <code title={"SHA-256 " + instructions.sha256}>
                                {instructions.sha256.slice(0, 12)}
                            </code>
                        </Fact>
                        {skills && (
                            <Fact label={skills.skills?.length ? "Skills chosen" : "Skills"}>
                                {/* A check that read every skill of the folder doesn't name them. */}
                                {`${skills.skills?.length ? chosenSkillNames(skills.skills) : "All " + plural(skills.count, "skill", "skills")} · ${skills.name} · `}
                                <code title={"SHA-256 " + skills.sha256}>
                                    {skills.sha256.slice(0, 12)}
                                </code>
                            </Fact>
                        )}
                    </dl>
                </section>
            )}
            {run && <UsageFacts run={run} />}
            {!report && (
                <p className="facts-note">
                    After the check, you'll see the branch, commit and changes here.
                </p>
            )}
        </div>
    );
}

function hasUsage(usage: Usage | null | undefined): usage is Usage {
    return !!usage && isConsumption(usage.total);
}

/** "median 900k tokens over 12 checks". */
function medianOf(group: Group): string {
    return `median ${compactCount(group.median)} tokens over ${plural(group.count, "check", "checks")}`;
}

/** What the check used, and how it compares with the check before it and the other saved checks. */
function UsageFacts({ run }: { run: ReviewRun }) {
    const checks = useChecks();
    const usage = run.report?.usage;
    if (!hasUsage(usage)) {
        return null;
    }
    const others = [...checks.runs.values()]
        .filter((other) => other !== run)
        .map((other) => other.report?.usage)
        .filter(hasUsage);
    const comparison = compareWithOthers(usage, others);
    const tokens = tokensOf(usage.total);
    const previous = run.previousUsage;
    const citations =
        usage.citations && isConsumption(usage.citations) ? usage.citations : undefined;
    const code = [
        usage.history ? "Git worktrees, with history" : "Archives, without history",
        usage.tools ? "Obvizard's tools offered" : "without Obvizard's tools",
    ].join(" · ");

    return (
        <section className="facts-section">
            <h3>Usage</h3>
            <dl>
                <Fact label="This check">{describeConsumption(usage.total) || "Not reported"}</Fact>
                {citations && (
                    <>
                        <Fact label="Review">{describeConsumption(usage.review)}</Fact>
                        <Fact label="Citation check">{describeConsumption(citations)}</Fact>
                    </>
                )}
                <Fact label="Code read from">{code}</Fact>
                {previous && tokensOf(previous) > 0 && (
                    <Fact label="Previous check">
                        {`${compactCount(tokensOf(previous))} tokens · this one used ${relativeChange(tokens, tokensOf(previous))}`}
                    </Fact>
                )}
                {comparison.others && (
                    <Fact label="Your other checks">
                        {`${medianOf(comparison.others)} · this one used ${relativeChange(tokens, comparison.others.median)}`}
                    </Fact>
                )}
                {comparison.withTools && comparison.withoutTools && (
                    <>
                        <Fact label="With Obvizard's tools">{medianOf(comparison.withTools)}</Fact>
                        <Fact label="Without them">{medianOf(comparison.withoutTools)}</Fact>
                    </>
                )}
            </dl>
        </section>
    );
}
