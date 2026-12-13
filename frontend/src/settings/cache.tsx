import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { SourceCacheService } from "../../bindings/obvizard/internal/app";
import type { Source } from "../../bindings/obvizard/internal/sourcecache";
import { useApp } from "../app";
import { fileSize, plural } from "../lib/format";
import { openGitHub, prNumber, repositoryTitle } from "../lib/pulls";
import { Pill, RelativeTime } from "../ui/common";

interface Actions {
    busy: boolean;
    pin: (source: Source) => void;
    remove: (source: Source) => void;
}

function Version({ source, actions }: { source: Source; actions: Actions }) {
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

function Repository({ name, items, actions }: { name: string; items: Source[]; actions: Actions }) {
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
                <Version key={source.sha} source={source} actions={actions} />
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

export function Cache() {
    const { settings, feedback } = useApp();
    const [pending, setPending] = useState<string>();
    const client = useQueryClient();
    const queryKey = ["sourceCache"];
    const { data, error } = useQuery({
        queryKey,
        queryFn: () => SourceCacheService.Summary(),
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

    const sources = (data?.sources ?? []).filter((source) => source.sha !== pending);
    const groups = new Map<string, Source[]>();
    for (const source of sources) {
        const name = source.repository || "Other";
        groups.set(name, [...(groups.get(name) ?? []), source]);
    }

    const actions: Actions = {
        busy: isPending,
        pin(source) {
            mutate(() => SourceCacheService.Keep(source.sha, !source.kept));
        },
        remove(source) {
            feedback.notify({
                text: `Version removed · ${fileSize(source.bytes)} freed`,
                undo: () => setPending(undefined),
                onEnd: () => {
                    setPending(undefined);
                    mutate(() => SourceCacheService.Remove(source.sha));
                },
            });
            setPending(source.sha);
        },
    };

    return (
        <section className="settings-card" aria-labelledby="sources-title">
            <header className="card-header-row">
                <div>
                    <h2 id="sources-title">Downloaded code</h2>
                    <p>
                        Kept on your computer so checking again is quick. Pinned versions are never
                        cleaned up.
                    </p>
                </div>
                <button
                    id="clear-source-cache"
                    type="button"
                    className="button secondary small"
                    disabled={isPending || !sources.some((source) => !source.kept)}
                    onClick={() => {
                        feedback.dismiss();
                        mutate(() => SourceCacheService.ClearUnkept());
                    }}
                >
                    Clean up unpinned
                </button>
            </header>
            <div className="cache-meter">
                <span id="source-cache-text">
                    {error ? (
                        "Obvizard couldn't read its download folder."
                    ) : sources.length && data ? (
                        <>
                            <strong>{fileSize(data.bytes)}</strong> of {fileSize(data.limit)} used
                        </>
                    ) : (
                        "Nothing downloaded yet"
                    )}
                </span>
                <div className="meter" role="presentation">
                    <span
                        id="source-cache-bar"
                        style={{
                            width:
                                (data?.limit ? Math.min(100, (data.bytes / data.limit) * 100) : 0) +
                                "%",
                        }}
                    />
                </div>
            </div>
            <div id="source-cache-list" className="cache-table-wrap">
                {groups.size > 0 && (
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
                                <Repository
                                    key={name}
                                    name={name}
                                    items={items}
                                    actions={actions}
                                />
                            ))}
                    </table>
                )}
            </div>
            <p id="source-cache-undo" className="cache-undo">
                {sources.length > 0 &&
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
