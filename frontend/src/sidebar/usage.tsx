import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Icon } from "../ui/icon";
import { useClock } from "../lib/hooks";
import { relativeTime } from "../lib/format";
import { Events } from "@wailsio/runtime";
import { ClaudeUsage as ClaudeUsageEvent } from "../../bindings/events";
import { describeUsage, labels, mergeUsage, periods, type UsageSnapshot } from "../lib/usage";
import { WorkspaceService } from "../../bindings/obvizard/internal/app";
import { Kind } from "../../bindings/obvizard/internal/agent";
import type { Assistant } from "../lib/assistant";
import { assistantShortName } from "../lib/assistant";
import { parseStored, Preference, savePreference } from "../lib/storage";

export function UsagePanel({
    agent,
    saved,
    codexPath,
}: {
    agent: Assistant;
    saved?: string;
    codexPath: string;
}) {
    const client = useQueryClient();
    const claude = useQuery({
        queryKey: ["claudeUsage"],
        initialData: () => parseStored<UsageSnapshot | null>(saved, null) ?? {},
        enabled: false,
    });

    useEffect(
        () =>
            Events.On(ClaudeUsageEvent, ({ data }) => {
                const snapshot = client.setQueryData<UsageSnapshot>(["claudeUsage"], (prev) =>
                    mergeUsage(prev ?? {}, data, Date.now())
                );
                void savePreference(Preference.claudeUsage, JSON.stringify(snapshot)).catch(
                    () => undefined
                );
            }),
        [client]
    );
    const codex = useQuery({
        queryKey: ["codexUsage", codexPath],
        enabled: agent === Kind.KindCodex,
        // Asks Codex for the account's current limits; each read starts Codex, so not too often.
        queryFn: () => WorkspaceService.CodexUsage(codexPath),
        refetchInterval: 5 * 60000,
        refetchOnWindowFocus: true,
        select: ({ usage, recordedAt }) => (recordedAt ? mergeUsage({}, usage, recordedAt) : {}),
    });
    const now = useClock(60000);
    const { shown, note, tooltip } = describeUsage(
        agent === Kind.KindCodex ? (codex.data ?? {}) : claude.data,
        agent,
        now
    );

    // A quiet action: a spinning icon while it reads, a short note if it fails, no toast.
    const [refreshing, setRefreshing] = useState(false);
    const [failed, setFailed] = useState(false);
    const failure = useRef(0);
    // A ref, not the state: two quick clicks arrive before React has re-rendered.
    const reading = useRef(false);
    useEffect(() => () => window.clearTimeout(failure.current), []);
    async function refresh() {
        if (reading.current) {
            return;
        }
        reading.current = true;
        setRefreshing(true);
        window.clearTimeout(failure.current);
        setFailed(false);
        const result = await codex.refetch();
        reading.current = false;
        setRefreshing(false);
        if (result.isError) {
            setFailed(true);
            failure.current = window.setTimeout(() => setFailed(false), 4000);
        }
    }

    return (
        <UsageView
            agent={agent}
            shown={shown}
            note={failed ? "Couldn't refresh · try again" : note}
            tooltip={tooltip}
            // Only Codex usage can be read again on demand; Claude reports it during a check.
            refresh={
                agent === Kind.KindCodex
                    ? { run: refresh, busy: refreshing, updated: codex.dataUpdatedAt || undefined }
                    : undefined
            }
        />
    );
}

type UsageProps = ReturnType<typeof describeUsage> & {
    agent: Assistant;
    refresh?: { run: () => void; busy: boolean; updated?: number };
};

export function UsageView({ agent, shown, note, tooltip, refresh }: UsageProps) {
    const name = assistantShortName(agent);
    const value =
        shown?.percent !== undefined
            ? `${Math.round(shown.percent)}%`
            : shown?.status === "rejected"
              ? "Limit"
              : shown?.status === "allowed_warning"
                ? "Near"
                : "—";
    return (
        <section className="usage" aria-labelledby="usage-title" title={tooltip}>
            <div className="usage-head">
                <h2 id="usage-title" className="usage-title">
                    {shown ? `${name} · ${periods[shown.key]}` : `${name} usage`}
                </h2>
                <strong id="usage-value">{shown && value}</strong>
                {refresh && (
                    <button
                        className="usage-refresh"
                        aria-label="Refresh usage"
                        title={
                            refresh.updated
                                ? `Refresh usage · updated ${relativeTime(refresh.updated)}`
                                : "Refresh usage"
                        }
                        aria-busy={refresh.busy || undefined}
                        disabled={refresh.busy}
                        onClick={refresh.run}
                    >
                        <Icon name="rerun" size={14} />
                    </button>
                )}
            </div>
            <div id="usage-windows">
                {shown && (
                    <div className="usage-window" data-status={shown.status}>
                        <progress
                            max={100}
                            value={Math.min(
                                100,
                                shown.percent ?? (shown.status === "rejected" ? 100 : 0)
                            )}
                            aria-label={labels[shown.key] + " used"}
                        />
                    </div>
                )}
            </div>
            <p id="usage-note">{note}</p>
        </section>
    );
}
