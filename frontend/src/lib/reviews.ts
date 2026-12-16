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
    SavedReview,
    Triage as SavedTriage,
    WorkspaceConfig,
} from "../../bindings/obvizard/internal/app";
import { Kind } from "../../bindings/obvizard/internal/agent";
import { Effort, Stage } from "../../bindings/obvizard/internal/review";
import type { Consumption } from "../../bindings/obvizard/internal/agent";
import type { Report } from "../../bindings/obvizard/internal/review";
import { assistantName, isAssistant } from "./assistant";
import { draftKey } from "./drafts";
import type { Draft } from "./drafts";
import { carryTriage, pastFinding, restoreTriage, type PastFinding, type Triage } from "./triage";

/** The steps of a check, in order, with the label shown for each. */
export const stages: readonly (readonly [Stage, string])[] = [
    [Stage.StageSetup, "Checking your setup"],
    [Stage.StageGitHub, "Fetching the pull request"],
    [Stage.StageSources, "Preparing the code"],
    [Stage.StageAssistant, "Reviewing the changes"],
    [Stage.StageReport, "Checking the results"],
];

export interface JournalEntry {
    stage: Stage;
    message: string;
    at: number;
}

export type RunStatus = "queued" | "running" | "stopping" | "done" | "error" | "cancelled";

/**
 * A check of one draft, as the queue sees it. A run never changes once the queue has published
 * it: a change makes a new one, so React can tell by identity.
 */
export interface ReviewRun {
    readonly status: RunStatus;
    readonly entries: readonly JournalEntry[];
    readonly started?: number;
    readonly ended?: number;
    readonly report?: Report;
    readonly error?: string;
    readonly stopFailed?: boolean;
    /** The assistant reading the code, such as "Codex". Reports also say it. */
    readonly agent?: string;
    /** How thorough the check was asked to be. Only known for checks started since it was saved. */
    readonly effort?: Effort;
    /** The saved launch this result belongs to: choices on findings are saved against it. */
    readonly generation?: number;
    /** What the person decided about each finding, by finding id. */
    readonly triage?: Readonly<Record<string, Triage>>;
    /** The findings of the check before this one, to show what changed. Absent for a first check. */
    readonly previous?: readonly PastFinding[];
    /** What the check before this one used, to compare with. Absent when it didn't record it. */
    readonly previousUsage?: Consumption;
    /** The pull requests' titles by URL, known from the approval: they name the check while it runs. */
    readonly titles?: Partial<Record<string, string>>;
}

/** The assistant of a check, by its program name. Reports from before the choice existed were Claude Code's. */
export function runAgent(run: ReviewRun): string {
    return run.agent ?? run.report?.agent ?? "Claude Code";
}

export function isActive(run?: ReviewRun): boolean {
    return run?.status === "queued" || run?.status === "running" || run?.status === "stopping";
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

function knownEntries(entries: readonly JournalEntry[] | null | undefined): JournalEntry[] {
    return (entries ?? []).filter((entry) => stages.some(([stage]) => stage === entry.stage));
}

/** A check as the backend reports it, made into a run for the page. */
function runOf(job: ReviewJob): ReviewRun {
    return {
        status: job.status === JobStatus.$zero ? "queued" : job.status,
        entries: knownEntries(job.entries),
        started: job.started || undefined,
        ended: job.ended || undefined,
        report: job.report ?? undefined,
        error: job.error || undefined,
        agent: job.report?.agent || job.agent || undefined,
        effort: job.effort || undefined,
        generation: job.generation || undefined,
        titles: job.titles ?? undefined,
        previous: job.previous?.map(pastFinding),
        previousUsage: job.previousUsage ?? undefined,
    };
}

/** The backend identifier of a check the queue follows. */
interface FollowedJob {
    id: string;
    starting?: Promise<void>;
    /** Its report is shown but couldn't be saved: the backend keeps it, to try again. */
    unsaved?: boolean;
}

/**
 * Follows the checks the backend runs. The backend owns them, their saved reports included, so a
 * reload of the page doesn't stop them: the page asks for them again and keeps following them.
 *
 * The queue is a store outside React: `subscribe` and `getSnapshot` are for useSyncExternalStore,
 * and every change publishes a new map with new runs, never a changed one.
 */
export class ReviewQueue {
    private current: ReadonlyMap<string, ReviewRun> = new Map();
    private readonly listeners = new Set<() => void>();
    /** The check followed for each draft: active, or ended with a report still to save. */
    private readonly jobs = new Map<string, FollowedJob>();
    /** Only a job belonging to the generation loaded from SQLite may reattach after a reload. */
    private readonly reconnecting = new Map<string, number>();
    private sequence = 0;
    /** Choices on findings are written one after another, per check. */
    private readonly triageWrites = new Map<string, Promise<boolean>>();

    constructor(
        saved: readonly SavedReview[],
        private readonly warn: (message: string) => void,
        /** How many progress messages a check keeps, as the backend does (Limits). */
        private readonly journalEntries: number
    ) {
        this.restoreReports(saved);
        for (const review of saved) {
            if (review.generation) {
                this.reconnecting.set(draftKey(review), review.generation);
            }
        }
    }

    /** The runs by draft key, as last published. */
    get runs(): ReadonlyMap<string, ReviewRun> {
        return this.current;
    }

    readonly subscribe = (listener: () => void) => {
        this.listeners.add(listener);
        return () => {
            this.listeners.delete(listener);
        };
    };

    readonly getSnapshot = () => this.current;

    /** Publishes the runs after `change`, which works on a copy. */
    private publish(change: (runs: Map<string, ReviewRun>) => void) {
        const next = new Map(this.current);
        change(next);
        this.current = next;
        for (const listener of this.listeners) {
            listener();
        }
    }

    private show(key: string, run: ReviewRun | undefined) {
        this.publish((runs) => {
            if (run) {
                runs.set(key, run);
            } else {
                runs.delete(key);
            }
        });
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
            if (isActive(this.current.get(key))) {
                return true;
            }
        }
        return false;
    }

    restoreReports(saved: readonly SavedReview[]) {
        this.forgetMissing(saved);
        this.publish((runs) => {
            for (const review of saved) {
                const key = draftKey(review);
                if (this.jobs.has(key)) {
                    continue;
                }
                if (review.run) {
                    runs.set(key, this.restore(review));
                } else if (runs.get(key)?.status === "done") {
                    runs.delete(key);
                }
            }
        });
    }

    enqueue(draft: Draft, workspace: WorkspaceConfig, effort: Effort, approval: ReviewApproval) {
        const key = draftKey(draft);
        if (isActive(this.current.get(key))) {
            return;
        }
        // A report that was never saved gives way to the new check.
        const unsaved = this.jobs.get(key);
        if (unsaved) {
            void ReviewService.ForgetReview(unsaved.id).catch(() => undefined);
        }
        const jobId = `${Date.now()}-${++this.sequence}-${Math.random().toString(36).slice(2, 8)}`;
        const run: ReviewRun = {
            status: "queued",
            entries: [],
            effort,
            agent: assistantName(isAssistant(workspace.agent) ? workspace.agent : Kind.KindClaude),
            titles: approvedTitles(approval),
        };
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
        this.show(key, run);
        starting.catch((error: unknown) => {
            if (this.jobs.get(key)?.id !== jobId) {
                return;
            }
            this.jobs.delete(key);
            this.show(key, {
                ...run,
                status: "error",
                error: error instanceof Error ? error.message : String(error),
                ended: Date.now(),
            });
        });
    }

    async cancel(key: string) {
        const run = this.current.get(key);
        const job = this.jobs.get(key);
        if (!run || !isActive(run) || !job || (run.status === "stopping" && !run.stopFailed)) {
            return;
        }
        this.show(key, { ...run, status: "stopping", stopFailed: false });
        const followed = () => this.jobs.get(key) === job;
        try {
            // Escape can arrive before StartReview has registered the job.
            await job.starting;
            if (!followed()) {
                return;
            }
            await this.receiveState(await ReviewService.CancelReview(job.id));
        } catch {
            if (!followed()) {
                return;
            }
            const jobs = await ReviewService.ReviewJobs().catch(() => null);
            if (!followed()) {
                return;
            }
            const actual = jobs?.find((item) => item.jobId === job.id);
            if (actual && !isActive(runOf(actual))) {
                await this.receiveState(actual);
                return;
            }
            const shown = actual ? runOf(actual) : (this.current.get(key) ?? run);
            this.show(key, { ...shown, stopFailed: true });
        }
    }

    forgetMissing(drafts: readonly Draft[]) {
        const valid = new Set(drafts.map(draftKey));
        for (const key of this.reconnecting.keys()) {
            if (!valid.has(key)) {
                this.reconnecting.delete(key);
            }
        }
        for (const key of this.triageWrites.keys()) {
            if (!valid.has(key)) {
                this.triageWrites.delete(key);
            }
        }
        const gone = [...this.current.keys()].filter((key) => !valid.has(key));
        if (!gone.length) {
            return;
        }
        for (const key of gone) {
            const job = this.jobs.get(key);
            this.jobs.delete(key);
            if (job) {
                void ReviewService.CancelReview(job.id)
                    .then(() => ReviewService.ForgetReview(job.id))
                    .catch(() => undefined);
            }
        }
        this.publish((runs) => gone.forEach((key) => runs.delete(key)));
    }

    /**
     * Records what the person decided about a finding, or clears it with no choice. The change shows
     * at once and is undone if it can't be saved.
     */
    setTriage(draft: Draft, id: string, choice: Triage | undefined): Promise<void> {
        const key = draftKey(draft);
        const run = this.current.get(key);
        if (run?.status !== "done" || !run.report || this.jobs.has(key)) {
            return Promise.resolve();
        }
        const before = run.triage?.[id];
        const next = withChoice(run.triage, id, choice);
        this.show(key, { ...run, triage: next });
        return this.writeTriage(key, draft, run.generation, next).then((saved) => {
            if (saved) {
                return;
            }
            // Only undo what this call changed, and only on the result still shown.
            const shown = this.current.get(key);
            if (
                shown &&
                shown.report === run.report &&
                shown.generation === run.generation &&
                shown.triage?.[id] === choice
            ) {
                this.show(key, { ...shown, triage: withChoice(shown.triage, id, before) });
            }
            this.warn("Obvizard couldn't save this choice. Try again.");
        });
    }

    /** Saves the choices on the report of launch `generation`, after the writes already asked for. */
    private writeTriage(
        key: string,
        draft: Draft,
        generation: number | undefined,
        choices: Readonly<Record<string, Triage>> | undefined
    ): Promise<boolean> {
        const write = (this.triageWrites.get(key) ?? Promise.resolve(true))
            .then(() => StorageService.SaveTriage(draft, generation ?? 0, { ...choices }))
            .catch(() => false);
        this.triageWrites.set(key, write);
        return write;
    }

    /**
     * A finished run with the choices that apply to its findings. Choices made on the report before
     * are carried to the findings reported again, and saved against this report, once.
     */
    private withTriage(draft: Draft, run: ReviewRun, saved: SavedTriage | null | undefined) {
        const choices = restoreTriage(saved?.choices);
        if (!saved || !run.report || saved.generation === run.generation) {
            return { ...run, triage: choices };
        }
        const carried = carryTriage(choices, run.previous ?? [], run.report.findings ?? []);
        void this.writeTriage(draftKey(draft), draft, run.generation, carried);
        return { ...run, triage: carried };
    }

    /** A check as it was saved, made into a run for the page. */
    private restore(review: SavedReview): ReviewRun {
        const saved = review.run!;
        const run: ReviewRun = {
            status: "done",
            report: saved.report,
            entries: knownEntries(saved.entries),
            started: saved.started || undefined,
            ended: saved.ended || undefined,
            agent: saved.agent || undefined,
            effort: saved.effort || undefined,
            generation: saved.generation || undefined,
            previous: saved.previous?.map(pastFinding),
            previousUsage: saved.previousUsage ?? undefined,
        };
        const draft = { primary: review.primary, companion: review.companion || undefined };
        return this.withTriage(draft, run, review.triage);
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
            // A report the backend couldn't save gets another try with each reload.
            const latest = job.saveError
                ? await ReviewService.RetrySave(job.jobId).catch(() => job)
                : job;
            if (signal.aborted) {
                return;
            }
            await this.receiveState(latest);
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
        const run = key === undefined ? undefined : this.current.get(key);
        if (key === undefined || run?.status !== "running") {
            return;
        }
        const entry = { stage: event.stage, message: event.message, at: event.at };
        this.show(key, { ...run, entries: [...run.entries, entry].slice(-this.journalEntries) });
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
        if (!known || known.id !== job.jobId) {
            return;
        }
        const run = runOf(job);
        const shown = this.current.get(key);
        if (isActive(run)) {
            if (
                shown?.status === "stopping" ||
                (shown?.status === "running" && run.status === "queued")
            ) {
                return;
            }
            this.show(key, run);
            return;
        }
        if (job.saveError) {
            // The backend keeps the report and the page keeps following it: a reload tries again.
            if (!known.unsaved) {
                known.unsaved = true;
                this.warn(job.saveError);
            }
            this.show(key, run);
            return;
        }
        // The event and the cancellation reply can both contain the same result: the first one
        // ends the job here, and the second finds nothing to follow.
        this.jobs.delete(key);
        void ReviewService.ForgetReview(job.jobId).catch(() => undefined);
        if (!job.superseded) {
            // The backend saved the report before saying the check was done.
            this.show(key, run.status === "done" ? this.withTriage(draft, run, job.triage) : run);
            return;
        }
        // Another window removed this draft or started it again: show what it saved instead.
        this.warn(
            "This check was superseded or removed in another window. Its result was discarded."
        );
        const state = await StorageService.Load().catch(() => undefined);
        if (this.jobs.has(key)) {
            return;
        }
        const latest = state?.reviews?.find((item) => draftKey(item) === key);
        this.show(key, latest?.run ? this.restore(latest) : undefined);
    }
}

/** The choices with one more, or one fewer when `choice` is undefined. */
function withChoice(
    triage: Readonly<Record<string, Triage>> | undefined,
    id: string,
    choice: Triage | undefined
): Record<string, Triage> | undefined {
    const next = { ...triage };
    if (choice) {
        next[id] = choice;
    } else {
        delete next[id];
    }
    return Object.keys(next).length ? next : undefined;
}
