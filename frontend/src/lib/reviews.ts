import { Events } from "@wailsio/runtime";
import {
    ReviewProgress as ReviewProgressEvent,
    ReviewState as ReviewStateEvent,
} from "../../bindings/events";
import { JobStatus, ReviewService, StorageService } from "../../bindings/obvizard/internal/app";
import type {
    ReviewApproval,
    ReviewJob,
    ReviewProgress,
    WorkspaceConfig,
} from "../../bindings/obvizard/internal/app";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { Effort, Stage } from "../../bindings/obvizard/internal/review";
import type { Consumption } from "../../bindings/obvizard/internal/agent";
import type { Report } from "../../bindings/obvizard/internal/review";
import type { Review } from "../../bindings/obvizard/internal/storage";
import { assistantName, isAssistant } from "./assistant";
import { isConsumption } from "./consumption";
import { draftKey } from "./drafts";
import type { Draft } from "./drafts";
import { parseStored } from "./storage";
import {
    carryTriage,
    isPastFinding,
    pastFindings,
    restoreTriage,
    type PastFinding,
    type Triage,
} from "./triage";

/** The backend keeps the same number. */
const maxJournalEntries = 160;

/** The steps of a check, in order, with the label shown for each. */
export const stages: readonly (readonly [Stage, string])[] = [
    [Stage.StageSetup, "Checking your setup"],
    [Stage.StageGitHub, "Fetching the pull request"],
    [Stage.StageSources, "Preparing the code"],
    [Stage.StageClaude, "Reviewing the changes"],
    [Stage.StageReport, "Checking the results"],
];

export interface JournalEntry {
    stage: Stage;
    message: string;
    at: number;
}

export type RunStatus = "queued" | "running" | "stopping" | "done" | "error" | "cancelled";

/** A check of one draft, as the queue sees it. Saved with its report. */
export interface ReviewRun {
    status: RunStatus;
    entries: JournalEntry[];
    started?: number;
    ended?: number;
    report?: Report;
    error?: string;
    stopFailed?: boolean;
    /** The assistant reading the code, such as "Codex". Reports also say it. */
    agent?: string;
    /** How thorough the check was asked to be. Only known for checks started since it was saved. */
    effort?: Effort;
    /** The saved launch this result belongs to: choices on findings are saved against it. */
    generation?: number;
    /** What the person decided about each finding, by finding id. */
    triage?: Record<string, Triage>;
    /** The findings of the check before this one, to show what changed. Absent for a first check. */
    previous?: PastFinding[];
    /** What the check before this one used, to compare with. Absent when it didn't record it. */
    previousUsage?: Consumption;
    /** The pull requests' titles by URL, known from the approval: they name the check while it runs. */
    titles?: Partial<Record<string, string>>;
}

/** The assistant of a check, by its program name. Reports from before the choice existed were Claude Code's. */
export function runAgent(run: ReviewRun): string {
    return run.agent ?? run.report?.agent ?? "Claude Code";
}

export function isActive(run?: ReviewRun): boolean {
    return run?.status === "queued" || run?.status === "running" || run?.status === "stopping";
}

function isReport(value: unknown): value is Report {
    if (
        !value ||
        typeof value !== "object" ||
        !("summary" in value) ||
        typeof value.summary !== "string"
    ) {
        return false;
    }

    return (
        "sources" in value &&
        Array.isArray(value.sources) &&
        value.sources.every((source) => source && typeof source === "object") &&
        "findings" in value &&
        Array.isArray(value.findings) &&
        value.findings.every((finding) => typeof finding?.path === "string")
    );
}

/** Older versions saved the bare report; newer ones save the whole run. */
function restoreRun(stored: string, generation?: number): ReviewRun | undefined {
    const value = parseStored<unknown>(stored, null);
    if (isReport(value)) {
        return { status: "done", entries: [], report: value, generation };
    }
    if (!value || typeof value !== "object" || !("report" in value) || !isReport(value.report)) {
        return undefined;
    }
    const run = value as Partial<ReviewRun>;
    return {
        status: "done",
        report: value.report,
        entries: Array.isArray(run.entries)
            ? run.entries.filter(
                  (entry) => typeof entry?.message === "string" && Number.isFinite(entry.at)
              )
            : [],
        started: run.started,
        ended: run.ended,
        agent: typeof run.agent === "string" ? run.agent : undefined,
        effort:
            typeof run.effort === "string" &&
            (Object.values(Effort) as string[]).includes(run.effort)
                ? run.effort
                : undefined,
        generation: generation || run.generation || undefined,
        triage: restoreTriage(run.triage),
        previous: Array.isArray(run.previous) ? run.previous.filter(isPastFinding) : undefined,
        previousUsage: isConsumption(run.previousUsage) ? run.previousUsage : undefined,
    };
}

/** The titles the person saw when approving a check, by pull request URL. */
function approvedTitles(approval: ReviewApproval): Partial<Record<string, string>> | undefined {
    const titles = Object.fromEntries(
        (approval.pulls ?? [])
            .filter((pull) => pull.title)
            .map((pull) => [pull.url, pull.title ?? ""])
    );
    return Object.keys(titles).length ? titles : undefined;
}

/** A check as the backend reports it, made into a run for the page. */
function runOf(job: ReviewJob): ReviewRun {
    return {
        status: job.status === JobStatus.$zero ? "queued" : job.status,
        entries: (job.entries ?? []).filter((entry) =>
            stages.some(([stage]) => stage === entry.stage)
        ),
        started: job.started || undefined,
        ended: job.ended || undefined,
        report: job.report ?? undefined,
        error: job.error || undefined,
        agent: job.report?.agent || job.agent || undefined,
        effort: job.effort || undefined,
        generation: job.generation || undefined,
        titles: job.titles ?? undefined,
    };
}

/**
 * Follows the checks the backend runs. The backend owns them, so a reload of the page doesn't stop them:
 * the page asks for them again and keeps following them. A check ends here once its report is saved.
 */
export class ReviewQueue {
    readonly runs = new Map<string, ReviewRun>();
    /** The backend identifier of each active or unsaved check, by draft. */
    private readonly jobs = new Map<
        string,
        { id: string; starting?: Promise<void>; finishing?: boolean }
    >();
    /** Only a job belonging to the generation loaded from SQLite may reattach after a reload. */
    private readonly reconnecting = new Map<string, number>();
    private sequence = 0;
    /** The result shown before a new check started, to compare with and carry choices from. */
    private readonly baselines = new Map<
        string,
        { previous: PastFinding[]; triage?: Record<string, Triage>; usage?: Consumption }
    >();
    /** Choices on findings are written one after another, per check. */
    private readonly triageWrites = new Map<string, Promise<void>>();

    constructor(
        saved: Review[],
        private readonly changed: () => void,
        private readonly warn: (message: string) => void
    ) {
        this.restoreReports(saved);
        for (const review of saved) {
            if (review.generation) {
                this.reconnecting.set(draftKey(review), review.generation);
            }
        }
    }

    connect() {
        const offProgress = Events.On(ReviewProgressEvent, ({ data }) =>
            this.receiveProgress(data)
        );
        const offState = Events.On(ReviewStateEvent, ({ data }) => {
            if (data) {
                void this.receiveState(data);
            }
        });
        const controller = new AbortController();
        void this.reconnect(controller.signal);
        return () => {
            controller.abort();
            offProgress();
            offState();
        };
    }

    hasActiveJobs(): boolean {
        for (const key of this.jobs.keys()) {
            if (isActive(this.runs.get(key))) {
                return true;
            }
        }
        return false;
    }

    restoreReports(saved: Review[]) {
        this.forgetMissing(saved);
        for (const review of saved) {
            const key = draftKey(review);
            if (this.jobs.has(key)) {
                continue;
            }
            const run = restoreRun(review.report, review.generation);
            if (run) {
                this.runs.set(key, run);
            } else if (this.runs.get(key)?.status === "done") {
                this.runs.delete(key);
            }
        }
    }

    enqueue(draft: Draft, workspace: WorkspaceConfig, effort: Effort, approval: ReviewApproval) {
        const key = draftKey(draft);
        if (isActive(this.runs.get(key))) {
            return;
        }
        const jobId = `${Date.now()}-${++this.sequence}-${Math.random().toString(36).slice(2, 8)}`;
        this.rememberBaseline(key);
        const run: ReviewRun = {
            status: "queued",
            entries: [],
            effort,
            agent: assistantName(isAssistant(workspace.agent) ? workspace.agent : Kind.KindClaude),
            titles: approvedTitles(approval),
        };
        this.runs.set(key, run);
        this.reconnecting.delete(key);
        const starting = ReviewService.StartReview({
            jobId,
            primary: draft.primary,
            companion: draft.companion ?? "",
            workspace,
            effort,
            approval,
        });
        this.jobs.set(key, { id: jobId, starting });
        this.changed();
        starting.catch((error: unknown) => {
            if (this.jobs.get(key)?.id !== jobId) {
                return;
            }
            this.jobs.delete(key);
            run.status = "error";
            run.error = error instanceof Error ? error.message : String(error);
            run.ended = Date.now();
            this.runs.set(key, run);
            this.changed();
        });
    }

    async cancel(key: string) {
        const run = this.runs.get(key);
        const job = this.jobs.get(key);
        if (
            !run ||
            !isActive(run) ||
            !job ||
            job.finishing ||
            (run.status === "stopping" && !run.stopFailed)
        ) {
            return;
        }
        run.status = "stopping";
        run.stopFailed = false;
        this.changed();
        try {
            // Escape can arrive before StartReview has registered the job.
            await job.starting;
            if (this.jobs.get(key) !== job || job.finishing) {
                return;
            }
            await this.receiveState(await ReviewService.CancelReview(job.id));
        } catch {
            if (this.jobs.get(key) !== job || job.finishing) {
                return;
            }
            const jobs = await ReviewService.ReviewJobs().catch(() => null);
            if (this.jobs.get(key) !== job || job.finishing) {
                return;
            }
            const actual = jobs?.find((item) => item.jobId === job.id);
            if (actual && !isActive(runOf(actual))) {
                await this.receiveState(actual);
                return;
            }
            const current = actual ? runOf(actual) : run;
            current.stopFailed = true;
            this.runs.set(key, current);
            this.changed();
        }
    }

    forgetMissing(drafts: Draft[]) {
        const valid = new Set(drafts.map(draftKey));
        for (const key of this.reconnecting.keys()) {
            if (!valid.has(key)) {
                this.reconnecting.delete(key);
            }
        }
        for (const key of this.baselines.keys()) {
            if (!valid.has(key)) {
                this.baselines.delete(key);
                this.triageWrites.delete(key);
            }
        }
        for (const key of this.runs.keys()) {
            if (valid.has(key)) {
                continue;
            }
            const job = this.jobs.get(key);
            this.jobs.delete(key);
            if (job) {
                void ReviewService.CancelReview(job.id)
                    .then(() => ReviewService.ForgetReview(job.id))
                    .catch(() => undefined);
            }
            this.runs.delete(key);
        }
    }

    /**
     * Records what the person decided about a finding, or clears it with no choice. The change shows
     * at once and is undone if it can't be saved.
     */
    setTriage(draft: Draft, id: string, choice: Triage | undefined): Promise<void> {
        const key = draftKey(draft);
        const run = this.runs.get(key);
        if (run?.status !== "done" || !run.report || this.jobs.has(key)) {
            return Promise.resolve();
        }
        const before = run.triage;
        const next = { ...before };
        if (choice) {
            next[id] = choice;
        } else {
            delete next[id];
        }
        run.triage = Object.keys(next).length ? next : undefined;
        this.changed();
        const report = JSON.stringify(run);
        const write = (this.triageWrites.get(key) ?? Promise.resolve())
            .catch(() => undefined)
            .then(async () => {
                const saved =
                    Boolean(run.generation) &&
                    (await StorageService.SaveReport(draft, run.generation!, report));
                if (!saved) {
                    throw new Error("not saved");
                }
            })
            .catch(() => {
                // Only undo what this call changed, and only on the result still shown.
                if (this.runs.get(key) === run && run.triage?.[id] === choice) {
                    const restored = { ...run.triage };
                    if (before?.[id]) {
                        restored[id] = before[id];
                    } else {
                        delete restored[id];
                    }
                    run.triage = Object.keys(restored).length ? restored : undefined;
                    this.changed();
                }
                this.warn("Obvizard couldn't save this choice. Try again.");
            });
        this.triageWrites.set(key, write);
        return write;
    }

    /** Keeps the result shown before a new check, unless one is already kept for this check. */
    private rememberBaseline(key: string) {
        const shown = this.runs.get(key);
        if (this.baselines.has(key) || shown?.status !== "done" || !shown.report) {
            return;
        }
        this.baselines.set(key, {
            previous: pastFindings(shown.report.findings ?? []),
            triage: shown.triage,
            usage: shown.report.usage?.total,
        });
    }

    /** After a reload, pick up the checks the backend is still running, and those that ended meanwhile. */
    private async reconnect(signal: AbortSignal) {
        let jobs: ReviewJob[];
        try {
            jobs = (await ReviewService.ReviewJobs()) ?? [];
        } catch {
            return;
        }
        for (const job of jobs) {
            if (signal.aborted) {
                return;
            }
            await this.receiveState(job);
        }
        if (signal.aborted) {
            return;
        }
        this.reconnecting.clear();
    }

    private keyOf(jobId: string): string | undefined {
        for (const [key, job] of this.jobs) {
            if (job.id === jobId) {
                return key;
            }
        }
        return undefined;
    }

    private receiveProgress(event: ReviewProgress | undefined) {
        if (!event || !stages.some(([stage]) => stage === event.stage)) {
            return;
        }
        const key = this.keyOf(event.jobId);
        const run = key === undefined ? undefined : this.runs.get(key);
        if (key === undefined || run?.status !== "running") {
            return;
        }
        run.entries.push({ stage: event.stage, message: event.message, at: event.at });
        if (run.entries.length > maxJournalEntries) {
            run.entries.shift();
        }
        this.changed();
    }

    private async receiveState(job: ReviewJob) {
        const draft = { primary: job.primary, companion: job.companion || undefined };
        const key = draftKey(draft);
        let known = this.jobs.get(key);
        if (!known && job.generation > 0 && this.reconnecting.get(key) === job.generation) {
            this.reconnecting.delete(key);
            known = { id: job.jobId };
            this.jobs.set(key, known);
        }
        // Never resurrect a finished job just because a late event has the same URLs.
        if (!known || known.id !== job.jobId || known.finishing) {
            return;
        }
        const run = runOf(job);
        const shown = this.runs.get(key);
        if (isActive(run)) {
            if (
                shown?.status === "stopping" ||
                (shown?.status === "running" && run.status === "queued")
            ) {
                return;
            }
            this.rememberBaseline(key);
            this.runs.set(key, run);
            this.changed();
            return;
        }
        // The event and the cancellation reply can both contain the same result.
        known.finishing = true;
        let result: ReviewRun | undefined = run;
        const baseline = this.baselines.get(key);
        if (run.status === "done" && baseline && run.report) {
            run.previous = baseline.previous;
            run.previousUsage = baseline.usage;
            run.triage = carryTriage(baseline.triage, baseline.previous, run.report.findings ?? []);
        }
        if (run.status === "done") {
            let saved: boolean;
            try {
                saved = await StorageService.SaveReport(draft, job.generation, JSON.stringify(run));
            } catch {
                if (this.jobs.get(key) !== known) {
                    return;
                }
                this.runs.set(key, run);
                this.changed();
                this.warn("The report is ready, but Obvizard couldn't save it on this computer.");
                // Keep the result in Go for a retry on reload.
                return;
            }
            if (!saved) {
                // Another window removed this draft or started a newer generation.
                const state = await StorageService.Load().catch(() => undefined);
                const latest = state?.reviews?.find((item) => draftKey(item) === key);
                result = latest ? restoreRun(latest.report, latest.generation) : undefined;
                this.warn(
                    "This check was superseded or removed in another window. Its result was discarded."
                );
            }
        }
        void ReviewService.ForgetReview(job.jobId).catch(() => undefined);
        if (this.jobs.get(key) !== known) {
            return;
        }
        this.jobs.delete(key);
        if (result?.status === "done") {
            this.baselines.delete(key);
        }
        if (result) {
            this.runs.set(key, result);
        } else {
            this.runs.delete(key);
        }
        this.changed();
    }
}
