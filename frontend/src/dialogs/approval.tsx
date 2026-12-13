import { useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { preview } from "../lib/preview";
import { assistantName, sharingNotice } from "../lib/assistant";
import { useApp } from "../app";
import { type Draft } from "../lib/drafts";
import { prNumber } from "../lib/pulls";
import { Dialog } from "./dialog";

export function Approval({ draft }: { draft: Draft }) {
    const { checks, preferences, setApproval, feedback } = useApp();
    const { config, effort } = preferences;
    const { agent } = config;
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
        checks.queue.enqueue(draft, config, effort, {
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
