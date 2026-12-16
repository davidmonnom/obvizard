import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { preview } from "../lib/preview";
import { type Assistant, assistantName, sharingNotice } from "../lib/assistant";
import { effortName, type Level, levels } from "../lib/effort";
import { useChecks, useFeedback, usePreferences, useShellActions } from "../app";
import { type Draft } from "../lib/drafts";
import { prNumber } from "../lib/pulls";
import { Dialog } from "./dialog";

export function Approval({ draft }: { draft: Draft }) {
    const checks = useChecks();
    const preferences = usePreferences();
    const { setApproval } = useShellActions();
    const feedback = useFeedback();
    const { config } = preferences;
    // Settings hold the defaults; a choice made here applies to this check only.
    const [agent, setAgent] = useState<Assistant>(config.agent);
    const [effort, setEffort] = useState<Level>(preferences.effort);
    const [include, setInclude] = useState(config.preselectContext === true);
    // A new dialog always requires a fresh scope and an explicit decision.
    const id = useId();
    const { data, error, isPending } = useQuery({
        queryKey: ["preview", id, draft],
        queryFn: ({ signal }) => preview(draft, signal),
        gcTime: 0,
        refetchOnReconnect: false,
    });
    const cancel = () => setApproval(undefined);

    function onStart() {
        if (!data || checks.saving || !checks.drafts.includes(draft)) {
            return;
        }
        cancel();
        feedback.warn("");
        checks.setTab("activity");
        checks.queue.enqueue(draft, { ...config, agent }, effort, {
            agent,
            pulls: data.pulls,
            includeContext: Boolean(data.context && include),
        });
    }

    return (
        <Dialog
            className="scope-dialog"
            title="scope-title"
            description="scope-notice"
            cancel={cancel}
        >
            <h2 id="scope-title">{`Check with ${assistantName(agent)}?`}</h2>
            <p className="quiet" id="scope-notice">
                {sharingNotice(agent)}
            </p>
            <p
                className="field-status"
                role="status"
                data-kind={error ? "error" : isPending ? "pending" : ""}
            >
                {isPending ? "Reading pull request details from GitHub…" : error?.message}
            </p>
            <ul className="scope-sources" aria-label="Repositories and branches">
                {data?.pulls.map((pull) => (
                    <li key={pull.url}>
                        <strong>{`${pull.repository} #${prNumber(pull.url)}`}</strong>
                        <div className="scope-refs">
                            {pull.headRepository !== pull.repository && pull.headRepository + " · "}
                            <bdi>{pull.headBranch || pull.headSha.slice(0, 12)}</bdi>
                            {" → "}
                            <bdi>{pull.branch}</bdi>
                            {pull.headBranch && (
                                <>
                                    {" · "}
                                    <code>{pull.headSha.slice(0, 12)}</code>
                                </>
                            )}
                        </div>
                    </li>
                ))}
            </ul>
            {data?.context && (
                <label className="scope-option">
                    <input
                        type="checkbox"
                        checked={include}
                        onChange={(event) => setInclude(event.target.checked)}
                    />
                    <span>
                        <strong>{`Also include ${data.context}`}</strong>
                        <span className="scope-refs">
                            Share code from the <bdi>{data.pulls[0]?.branch}</bdi> branch as
                            context.
                        </span>
                    </span>
                </label>
            )}
            {/* The same rows and segmented controls as Settings, which hold the defaults. */}
            <div className="setting-row" role="radiogroup" aria-labelledby={id + "-agent"}>
                <span className="setting-label" id={id + "-agent"}>
                    Assistant
                </span>
                <div className="setting-control">
                    <div className="segmented-control">
                        {([Kind.KindClaude, Kind.KindCodex] as const).map((option) => (
                            <label key={option} className="segment">
                                <input
                                    type="radio"
                                    name="check-agent"
                                    value={option}
                                    checked={agent === option}
                                    onChange={() => setAgent(option)}
                                />
                                <span>{assistantName(option)}</span>
                            </label>
                        ))}
                    </div>
                </div>
            </div>
            <div className="setting-row" role="radiogroup" aria-labelledby={id + "-effort"}>
                <span className="setting-label" id={id + "-effort"}>
                    Effort
                </span>
                <div className="setting-control">
                    <div className="segmented-control">
                        {levels.map((level) => (
                            <label key={level} className="segment">
                                <input
                                    type="radio"
                                    name="check-effort"
                                    value={level}
                                    checked={effort === level}
                                    onChange={() => setEffort(level)}
                                />
                                <span>{effortName(level)}</span>
                            </label>
                        ))}
                    </div>
                </div>
            </div>
            <footer className="dialog-actions">
                <button className="button secondary" onClick={cancel}>
                    Cancel
                </button>
                <button
                    className="button primary"
                    disabled={!data || checks.saving}
                    onClick={onStart}
                >
                    Start the check
                </button>
            </footer>
        </Dialog>
    );
}
