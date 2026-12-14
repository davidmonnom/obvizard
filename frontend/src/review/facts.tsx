import type { ReactNode } from "react";
import type { Draft } from "../lib/drafts";
import { plural } from "../lib/format";
import { draftUrls, openGitHub, prLabel, sourceFor } from "../lib/pulls";
import type { ReviewRun } from "../lib/reviews";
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
                    </dl>
                </section>
            )}
            {!report && (
                <p className="facts-note">
                    After the check, you'll see the branch, commit and changes here.
                </p>
            )}
        </div>
    );
}
