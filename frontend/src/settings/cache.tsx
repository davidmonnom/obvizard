import { type ReactNode, useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { CodeCacheService } from "../../bindings/obvizard/internal/app";
import type { Source, Summary } from "../../bindings/obvizard/internal/archivecache";
import type { Clone } from "../../bindings/obvizard/internal/gitrepo";
import { useFeedback, useShell } from "../app";
import { fileSize, plural } from "../lib/format";
import { openGitHub, prNumber, repositoryTitle } from "../lib/pulls";
import { Pill, RelativeTime } from "../ui/common";

interface Actions {
    busy: boolean;
    pin: (source: Source) => void;
    remove: (source: Source) => void;
}

function ArchiveVersion({ source, actions }: { source: Source; actions: Actions }) {
    const { repository, title, branch, sha, pullUrl, kept } = source;
    const name = title ? repositoryTitle(repository, title) : branch || sha.slice(0, 12);
    const label = kept ? "Unpin" : "Pin";

    return (
        <tr className="cache-row" data-kept={kept}>
            <td className="cache-name">
                <strong>{name}</strong>
                <span
                    className="cache-refs"
                    title={[title, repository, branch, sha].filter(Boolean).join("\n")}
                >
                    {pullUrl ? (
                        <a
                            href={pullUrl}
                            title="Open the pull request on GitHub"
                            onClick={(event) => {
                                event.preventDefault();
                                openGitHub(pullUrl);
                            }}
                        >
                            {`#${prNumber(pullUrl)}`}
                        </a>
                    ) : (
                        branch && <bdi>{branch}</bdi>
                    )}
                    {(pullUrl || branch) && <span className="provenance-dot">·</span>}
                    {sha.slice(0, 7)}
                </span>
            </td>
            <td className="cache-number">{fileSize(source.bytes)}</td>
            <td className="cache-number">
                <RelativeTime at={source.lastUsed} />
            </td>
            <td className="cache-actions">
                {kept && <Pill tone="pinned">Pinned</Pill>}
                <button
                    type="button"
                    className={kept ? "link-button" : "button secondary small"}
                    disabled={actions.busy}
                    title={kept ? undefined : "Never clean up this version"}
                    aria-label={label + " " + name}
                    onClick={() => actions.pin(source)}
                >
                    {label}
                </button>
                {!kept && (
                    <button
                        type="button"
                        className="link-button"
                        aria-label={"Remove " + name}
                        title="Remove now. Obvizard downloads it again if a check needs it."
                        onClick={() => actions.remove(source)}
                    >
                        Remove
                    </button>
                )}
            </td>
        </tr>
    );
}

function ArchiveRepository({
    name,
    items,
    actions,
}: {
    name: string;
    items: Source[];
    actions: Actions;
}) {
    const [expanded, setExpanded] = useState(false);
    const total = items.reduce((sum, item) => sum + item.bytes, 0);

    return (
        <tbody className="cache-group">
            <tr className="cache-group-row">
                <th scope="rowgroup" colSpan={4}>
                    <strong>{name}</strong>
                    {` · ${plural(items.length, "version", "versions")} · ${fileSize(total)}`}
                </th>
            </tr>
            {(expanded ? items : items.slice(0, 1)).map((source) => (
                <ArchiveVersion key={source.sha} source={source} actions={actions} />
            ))}
            {items.length > 1 && (
                <tr className="cache-more-row">
                    <td colSpan={4}>
                        <button
                            type="button"
                            className="link-button"
                            aria-expanded={expanded}
                            onClick={() => setExpanded(!expanded)}
                        >
                            {expanded
                                ? "Show fewer versions"
                                : "Show " +
                                  plural(items.length - 1, "more version", "more versions")}
                        </button>
                    </td>
                </tr>
            )}
        </tbody>
    );
}

function CloneRow({
    clone,
    busy,
    remove,
}: {
    clone: Clone;
    busy: boolean;
    remove: (clone: Clone) => void;
}) {
    return (
        <tr className="cache-row">
            <td className="cache-name">
                <strong>{clone.repository}</strong>
                <span className="cache-refs">
                    {plural(clone.commits, "commit kept", "commits kept")}
                </span>
            </td>
            <td className="cache-number">{fileSize(clone.bytes)}</td>
            <td className="cache-number">
                {clone.lastUsed ? <RelativeTime at={clone.lastUsed} /> : "Never"}
            </td>
            <td className="cache-actions">
                {clone.inUse ? (
                    <Pill tone="run">In use</Pill>
                ) : (
                    <button
                        type="button"
                        className="link-button"
                        disabled={busy}
                        aria-label={"Remove " + clone.repository}
                        title="Remove now. The next check of this repository clones it again."
                        onClick={() => remove(clone)}
                    >
                        Remove
                    </button>
                )}
            </td>
        </tr>
    );
}

function Clones({
    clones,
    busy,
    remove,
}: {
    clones: Clone[];
    busy: boolean;
    remove: (clone: Clone) => void;
}) {
    return (
        <div className="cache-table-wrap">
            {clones.length > 0 && (
                <table className="cache-table">
                    <thead>
                        <tr>
                            <th scope="col">Repository</th>
                            <th scope="col" className="cache-number">
                                Size
                            </th>
                            <th scope="col" className="cache-number">
                                Last used
                            </th>
                            <th scope="col" className="cache-actions">
                                Actions
                            </th>
                        </tr>
                    </thead>
                    <tbody>
                        {clones.map((clone) => (
                            <CloneRow
                                key={clone.repository}
                                clone={clone}
                                busy={busy}
                                remove={remove}
                            />
                        ))}
                    </tbody>
                </table>
            )}
        </div>
    );
}

function Archives({
    summary,
    actions,
    clear,
}: {
    summary: Summary;
    actions: Actions;
    clear: () => void;
}) {
    const sources = summary.sources ?? [];
    const groups = new Map<string, Source[]>();
    for (const source of sources) {
        const name = source.repository || "Other";
        groups.set(name, [...(groups.get(name) ?? []), source]);
    }
    return (
        <section className="cache-archives" aria-labelledby="archives-title">
            <header className="card-header-row">
                <div>
                    <h3 id="archives-title">Archives without history</h3>
                    <p>
                        Downloaded when Git couldn't be used. Pinned versions are never cleaned up.
                    </p>
                </div>
                <button
                    id="clear-source-cache"
                    type="button"
                    className="button secondary small"
                    disabled={actions.busy || !sources.some((source) => !source.kept)}
                    onClick={clear}
                >
                    Clean up unpinned
                </button>
            </header>
            <div className="cache-meter">
                <span>
                    <strong>{fileSize(summary.bytes)}</strong> of {fileSize(summary.limit)} used
                </span>
                <div className="meter" role="presentation">
                    <span
                        style={{
                            width:
                                (summary.limit
                                    ? Math.min(100, (summary.bytes / summary.limit) * 100)
                                    : 0) + "%",
                        }}
                    />
                </div>
            </div>
            <div id="source-cache-list" className="cache-table-wrap">
                <table className="cache-table">
                    <thead>
                        <tr>
                            <th scope="col">Pull request</th>
                            <th scope="col" className="cache-number">
                                Size
                            </th>
                            <th scope="col" className="cache-number">
                                Last used
                            </th>
                            <th scope="col" className="cache-actions">
                                Actions
                            </th>
                        </tr>
                    </thead>
                    {[...groups]
                        .sort(([a], [b]) => a.localeCompare(b))
                        .map(([name, items]) => (
                            <ArchiveRepository
                                key={name}
                                name={name}
                                items={items}
                                actions={actions}
                            />
                        ))}
                </table>
            </div>
        </section>
    );
}

/** The code checks download, and children: the settings about where it comes from. */
export function Cache({ children }: { children?: ReactNode }) {
    const { settings } = useShell();
    const feedback = useFeedback();
    // What the person removed, hidden while the undo is offered.
    const [pending, setPending] = useState<string>();
    const client = useQueryClient();
    const queryKey = ["codeCache"];
    const { data, error } = useQuery({
        queryKey,
        queryFn: () => CodeCacheService.Summary(),
        enabled: settings,
    });
    const {
        mutate,
        isPending,
        error: failure,
    } = useMutation({
        mutationFn: (change: () => Promise<void>) => change(),
        onSettled: () => client.invalidateQueries({ queryKey }),
    });

    const clones = (data?.clones ?? []).filter((clone) => "clone:" + clone.repository !== pending);
    const archives = data?.archives;
    const sources = (archives?.sources ?? []).filter((source) => source.sha !== pending);
    const total =
        clones.reduce((sum, clone) => sum + clone.bytes, 0) +
        sources.reduce((sum, source) => sum + source.bytes, 0);

    /** Removes after a few seconds, unless the person undoes it. */
    function removeLater(key: string, text: string, change: () => Promise<void>) {
        feedback.notify({
            text,
            undo: () => setPending(undefined),
            onEnd: () => {
                setPending(undefined);
                mutate(change);
            },
        });
        setPending(key);
    }

    const actions: Actions = {
        busy: isPending,
        pin(source) {
            mutate(() => CodeCacheService.KeepArchive(source.sha, !source.kept));
        },
        remove(source) {
            removeLater(source.sha, `Version removed · ${fileSize(source.bytes)} freed`, () =>
                CodeCacheService.RemoveArchive(source.sha)
            );
        },
    };

    return (
        <section className="settings-card" aria-labelledby="sources-title">
            <header className="card-header-row">
                <div>
                    <h2 id="sources-title">Downloaded code</h2>
                    <p>
                        A Git clone of each repository you check, kept on your computer: later
                        checks only download what changed.
                    </p>
                </div>
            </header>
            <div className="cache-meter">
                <span id="source-cache-text">
                    {error ? (
                        "Obvizard couldn't read its download folder."
                    ) : total > 0 ? (
                        <>
                            <strong>{fileSize(total)}</strong> on this computer
                        </>
                    ) : (
                        "Nothing downloaded yet"
                    )}
                </span>
                {data && !data.git && (
                    <span className="cache-note">
                        Git 2.32 or newer wasn't found, so checks download the code without its
                        history.
                    </span>
                )}
            </div>
            {children}
            <Clones
                clones={clones}
                busy={isPending}
                remove={(clone) =>
                    removeLater(
                        "clone:" + clone.repository,
                        `${clone.repository} removed · ${fileSize(clone.bytes)} freed`,
                        () => CodeCacheService.RemoveClone(clone.repository)
                    )
                }
            />
            {archives && sources.length > 0 && (
                <Archives
                    summary={{ ...archives, sources }}
                    actions={actions}
                    clear={() => {
                        feedback.dismiss();
                        mutate(() => CodeCacheService.ClearArchives());
                    }}
                />
            )}
            <p id="source-cache-undo" className="cache-undo">
                {(clones.length > 0 || sources.length > 0) &&
                    "Removed something by mistake? You can undo for a few seconds."}
            </p>
            {failure && (
                <p className="field-status" data-kind="error" role="alert">
                    {failure.message}
                </p>
            )}
        </section>
    );
}
