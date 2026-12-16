import { shortNameOf } from "./assistant";
import { runAgent, stages } from "./reviews";
import type { JournalEntry, ReviewRun } from "./reviews";
import { currentStage } from "./status";
import { Stage } from "../../bindings/obvizard/internal/review";

/** The "Activity" tab: where the check is, what happened so far, and the technical log. */

function stageHeadline(stage: Stage, reader: string): string {
    switch (stage) {
        case Stage.StageSetup:
            return "Checking your setup";
        case Stage.StageGitHub:
            return "Fetching the pull request";
        case Stage.StageSources:
            return "Preparing the code";
        case Stage.StageAssistant:
            return `${reader} is reading the code`;
        case Stage.StageReport:
            return "Checking the results";
        default:
            return "Getting started";
    }
}

/** "Claude" or "Codex", for sentences about a check. */
function reader(run: ReviewRun): string {
    return shortNameOf(runAgent(run)) ?? "The assistant";
}

/** "1:05": time since the check started. */
export function elapsed(ms: number): string {
    const seconds = Math.max(0, Math.round(ms / 1000));
    return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/** When the check started: its first message, or the time it was started. */
export function startOf(run: ReviewRun): number | undefined {
    return run.started ?? run.entries[0]?.at;
}

/** Short step names for the stepper, so each fits on one line under its circle. */
export const stepNames: Record<string, string> = {
    [Stage.StageSetup]: "Check setup",
    [Stage.StageGitHub]: "Fetch the PR",
    [Stage.StageSources]: "Prepare the code",
    [Stage.StageAssistant]: "Review the changes",
    [Stage.StageReport]: "Check the results",
};

/** What the check is doing now, in one sentence: the last message, read for people. */
export function currentActivity(run: ReviewRun, repositories: string[]): string {
    const last = run.entries.at(-1);
    if (!last) {
        return run.status === "queued"
            ? "Obvizard runs two checks at a time. This one starts as soon as another one finishes."
            : "Getting started.";
    }
    const call = toolCall(last.message);
    if (call?.verb === "read") {
        return `Reading ${fileName(call.target.split(" ")[0] ?? "") || "a file"}`;
    }
    if (call?.verb === "search") {
        return "Searching the code";
    }
    return plainMessage(last.message, repositories);
}

type ToolCall = { verb: "search" | "read"; target: string };

/** Tool calls arrive as "Search sources · …" and "Read · …" (see the claude package). */
export function toolCall(message: string): ToolCall | undefined {
    const [verb, ...rest] = message.split(" · ");
    if (verb === "Search sources") {
        return { verb: "search", target: rest.join(" · ") };
    }
    if (verb === "Read") {
        return { verb: "read", target: rest.join(" · ") };
    }
    return undefined;
}

export function fileName(path: string): string {
    return path.split("/").at(-1) ?? path;
}

export function countCalls(entries: readonly JournalEntry[]): { reads: number; searches: number } {
    let reads = 0;
    let searches = 0;
    for (const entry of entries) {
        const verb = toolCall(entry.message)?.verb;
        if (verb === "read") {
            reads++;
        } else if (verb === "search") {
            searches++;
        }
    }
    return { reads, searches };
}

/** A progress message without the "repo · " prefix the backend adds while preparing the code. */
export function plainMessage(message: string, repositories: string[]): string {
    for (const repository of repositories) {
        if (message.startsWith(`${repository} · `)) {
            const rest = message.slice(repository.length + 3);
            return rest.charAt(0).toUpperCase() + rest.slice(1);
        }
    }
    return message;
}

export function progress(run: ReviewRun, repositories: string[]) {
    const active = Math.max(currentStage(run), 0);
    const step = `${active + 1} of ${stages.length}`;
    switch (run.status) {
        case "queued":
            return ["Waiting", "Waiting for a free slot", currentActivity(run, repositories)];
        case "running":
            return [
                "Step " + step,
                stageHeadline(stages[active]?.[0] ?? Stage.$zero, reader(run)),
                currentActivity(run, repositories),
            ];
        case "stopping":
            return [
                "Stopping",
                "Waiting for the check to stop",
                "You can start another check of this pull request once this one stops.",
            ];
        case "done":
            return ["Done", "Check finished", ""];
        case "error": {
            // The banner above carries the reason; this card only says where it stopped.
            const id = stages[active]?.[0];
            const name = (id && stepNames[id]) || "this step";
            return [
                "Step " + step,
                `Stopped at “${name}”`,
                "The steps before it finished. Trying again starts from the beginning.",
            ];
        }
        case "cancelled":
            return ["Stopped", "You stopped this check", "Start it again whenever you like."];
    }
}

/** Fold consecutive tool calls, preserving newest-first order. */
export function logGroups(entries: readonly JournalEntry[]) {
    const groups: JournalEntry[][] = [];
    for (const entry of [...entries].reverse()) {
        const last = groups.at(-1);
        if (last?.[0] && toolCall(last[0].message) && toolCall(entry.message)) {
            last.push(entry);
        } else {
            groups.push([entry]);
        }
    }
    return groups;
}
