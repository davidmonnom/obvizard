import { type ReactNode, useId, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { preview } from "../lib/preview";
import { type Assistant, assistantName } from "../lib/assistant";
import { effortName, type Level, levels } from "../lib/effort";
import { useChecks, useFeedback, usePreferences, useShellActions } from "../app";
import { type Draft, draftKey } from "../lib/drafts";
import { draftUrls, prNumber } from "../lib/pulls";
import { approvedSkills, loadSkills, pointedSkills } from "../lib/skills";
import { Icon } from "../ui/icon";
import { Dialog } from "./dialog";
import { SkillPicker } from "./skill_picker";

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
    // What people wrote on GitHub and what CI reported: shared only when ticked.
    const [discussion, setDiscussion] = useState(config.preselectDiscussion === true);
    const [ci, setCI] = useState(config.preselectCI === true);
    const checkedBefore = Boolean(checks.runs.get(draftKey(draft))?.report);
    // A new dialog always requires a fresh scope and an explicit decision.
    const id = useId();
    const { data, error, isPending } = useQuery({
        queryKey: ["preview", id, draft],
        queryFn: ({ signal }) => preview(draft, signal),
        gcTime: 0,
        refetchOnReconnect: false,
    });
    // The skills are read again too. None is ticked at first, which reads them all: ticking some
    // limits the check to those.
    const folder = config.skills?.trim() ?? "";
    const skills = useQuery({
        queryKey: ["skills", id, folder],
        queryFn: ({ signal }) => loadSkills(folder, signal),
        enabled: Boolean(folder),
        gcTime: 0,
        retry: false,
        refetchOnReconnect: false,
    });
    const [chosen, setChosen] = useState<ReadonlySet<string>>(() => new Set());
    // A check can't read skills it can't list: the folder must be fixed, or cleared, in Settings.
    const skillsBlocked = Boolean(folder) && (skills.isPending || Boolean(skills.error));
    const cancel = () => setApproval(undefined);

    function onStart() {
        if (!data || skillsBlocked || checks.saving || !checks.drafts.includes(draft)) {
            return;
        }
        const approved = approvedSkills(skills.data ?? [], chosen);
        cancel();
        feedback.warn("");
        checks.setTab("activity");
        checks.queue.enqueue(draft, { ...config, agent }, effort, {
            agent,
            pulls: data.pulls,
            includeContext: Boolean(data.context && include),
            includeDiscussion: discussion,
            includeCI: ci,
            skills: approved,
            // What the dialog showed going with them: the check shares no other.
            pointedSkills: approved.length
                ? [...pointedSkills(skills.data ?? [], chosen).keys()]
                : [],
        });
    }

    const count = data?.pulls.length ?? draftUrls(draft).length;

    return (
        <Dialog
            className="scope-dialog"
            title="scope-title"
            description="scope-description"
            cancel={cancel}
        >
            <header className="scope-head">
                <h2 id="scope-title">
                    {count === 1 ? "Check this pull request" : `Check ${count} pull requests`}
                </h2>
                <p className="quiet" id="scope-description">
                    Choose who reads the code and what they can see.
                </p>
            </header>
            <p
                className="field-status"
                role="status"
                data-kind={error ? "error" : isPending ? "pending" : ""}
            >
                {isPending ? "Reading pull request details from GitHub…" : error?.message}
            </p>
            {/* One card per pull request: its name and commit, then where it comes from and goes. */}
            <ul className="scope-sources" aria-label="Repositories and branches">
                {data?.pulls.map((pull) => {
                    const from =
                        (pull.headRepository !== pull.repository ? pull.headRepository + ":" : "") +
                        (pull.headBranch || pull.headSha.slice(0, 12));
                    return (
                        <li key={pull.url}>
                            <span className="scope-pull">
                                <span className="scope-repo">{pull.repository}</span>
                                <span className="scope-number">#{prNumber(pull.url)}</span>
                            </span>
                            <code className="scope-sha" title={pull.headSha}>
                                {pull.headSha.slice(0, 7)}
                            </code>
                            <span
                                className="scope-refs"
                                title={`${from} → ${pull.branch} · ${pull.headSha}`}
                            >
                                <bdi>{from}</bdi>
                                <span aria-hidden="true">→</span>
                                <span className="visually-hidden">into</span>
                                <bdi>{pull.branch}</bdi>
                            </span>
                        </li>
                    );
                })}
            </ul>
            <div className="scope-settings">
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
                {/* The skills of the folder chosen in Settings: only those ticked go to the assistant. */}
                {folder && (
                    <div className="setting-row" role="group" aria-labelledby={id + "-skills"}>
                        <span className="setting-label" id={id + "-skills"}>
                            Skills
                        </span>
                        <div className="setting-control">
                            {skills.isPending ? (
                                <span className="field-hint">Reading the skills folder…</span>
                            ) : skills.error ? (
                                <span className="field-status" data-kind="error">
                                    {`${skills.error.message} Fix the skills folder in Settings, or clear it, to start the check.`}
                                </span>
                            ) : (
                                <>
                                    <SkillPicker
                                        id={id + "-skill"}
                                        skills={skills.data}
                                        chosen={chosen}
                                        onChange={setChosen}
                                    />
                                    <span className="field-hint">
                                        With none ticked, the check reads them all. Tick some to
                                        read only those: only their documents are shared.
                                    </span>
                                </>
                            )}
                        </div>
                    </div>
                )}
                {/* What else goes to the assistant: keys that stay down while on, nothing unless chosen. */}
                {data && (
                    <div className="setting-row" role="group" aria-labelledby={id + "-share"}>
                        <span className="setting-label" id={id + "-share"}>
                            Also share
                        </span>
                        <div className="setting-control">
                            <div className="scope-options">
                                {data.context && (
                                    <ShareToggle
                                        checked={include}
                                        onChange={setInclude}
                                        title={`Code from the ${data.pulls[0]?.branch} branch of ${data.context}, as context`}
                                    >
                                        <bdi>{data.context}</bdi>
                                    </ShareToggle>
                                )}
                                <ShareToggle
                                    checked={discussion}
                                    onChange={setDiscussion}
                                    title="The description, the issues it closes and the review comments, from GitHub"
                                >
                                    Discussion
                                </ShareToggle>
                                <ShareToggle
                                    checked={ci}
                                    onChange={setCI}
                                    title="What CI reported to GitHub for the head commit, failures included"
                                >
                                    CI results
                                </ShareToggle>
                            </div>
                            {checkedBefore && (
                                <span className="field-hint">
                                    The previous findings and your choices are always shared.
                                </span>
                            )}
                        </div>
                    </div>
                )}
            </div>
            <footer className="dialog-actions">
                <button className="button secondary" data-focus onClick={cancel}>
                    Cancel
                </button>
                <button
                    className="button primary"
                    disabled={!data || skillsBlocked || checks.saving}
                    onClick={onStart}
                >
                    {`Start with ${assistantName(agent)}`}
                </button>
            </footer>
        </Dialog>
    );
}

/** One more thing to share: a native checkbox drawn as a small key that stays down while on. */
function ShareToggle({
    checked,
    onChange,
    title,
    children,
}: {
    checked: boolean;
    onChange: (checked: boolean) => void;
    title: string;
    children: ReactNode;
}) {
    return (
        <label className="share-toggle" title={title}>
            <input
                type="checkbox"
                checked={checked}
                onChange={(event) => onChange(event.target.checked)}
            />
            <Icon name="check" size={14} />
            <span>{children}</span>
        </label>
    );
}
