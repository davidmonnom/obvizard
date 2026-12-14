import type { Finding, Report } from "../../bindings/obvizard/internal/review";
export type Tone =
    "ok" | "run" | "high" | "med" | "low" | "note" | "neutral" | "soft" | "pinned" | "";

import { plural } from "./format";
import { stages } from "./reviews";
import { openFindings } from "./triage";
import type { ReviewRun } from "./reviews";

/** How serious a finding is, in the words Obvizard uses everywhere: sidebar, verdict and cards. */
export type SeverityLevel = "high" | "medium" | "low" | "note";

/** Always a word with its colour, never the colour alone. */
export const severityLabels: Record<SeverityLevel, string> = {
    high: "To fix",
    medium: "To look at",
    low: "Nothing blocking",
    note: "Nothing blocking",
};
export const severityTones: Record<SeverityLevel, Tone> = {
    high: "high",
    medium: "med",
    low: "ok",
    note: "ok",
};
export const severityOrder: readonly (SeverityLevel | undefined)[] = [
    "high",
    "medium",
    "low",
    "note",
    undefined,
];
export const kindLabels: Record<string, string> = {
    regression: "Behaviour change",
    test: "Tests",
    preexisting: "Existing issue",
    observation: "Observation",
};

/** Observations are notes whatever severity the assistant gave them. */
export function severityOf(finding: Finding): SeverityLevel | undefined {
    if (finding.kind === "observation") {
        return "note";
    }
    return finding.severity === "high" ||
        finding.severity === "medium" ||
        finding.severity === "low"
        ? finding.severity
        : undefined;
}

export function countBySeverity(findings: Finding[]): Record<SeverityLevel, number> {
    const counts = { high: 0, medium: 0, low: 0, note: 0 };
    for (const finding of findings) {
        const level = severityOf(finding);
        if (level) {
            counts[level]++;
        }
    }
    return counts;
}

/** Index in `stages` of the step a check last reported, or -1. */
export function currentStage(run?: ReviewRun): number {
    return stages.findIndex(([id]) => id === run?.entries.at(-1)?.stage);
}

/** One short phrase and colour for a check, used in the sidebar. A partial check is said apart, by an icon. */
export function outcome(run?: ReviewRun): { text: string; tone: Tone; partial?: boolean } {
    switch (run?.status) {
        case "queued":
            return { text: "Waiting to start", tone: "" };
        case "stopping":
            return { text: "Stopping…", tone: "run" };
        case "running":
            return { text: stages[currentStage(run)]?.[1] ?? "Starting", tone: "run" };
        case "error":
            return { text: "Didn't finish", tone: "high" };
        case "cancelled":
            return { text: "Stopped", tone: "" };
        case "done": {
            const findings = run.report?.findings ?? [];
            // Findings marked as handled or not an issue no longer count.
            const counts = countBySeverity(openFindings(findings, run.triage));
            const partial = Boolean(run.report && incomplete(run.report));
            if (counts.high) {
                return { text: `${counts.high} to fix`, tone: "high", partial };
            }
            if (counts.medium) {
                return { text: `${counts.medium} to look at`, tone: "med", partial };
            }
            const reported = countBySeverity(findings);
            if (reported.high || reported.medium) {
                return { text: "All handled", tone: "ok", partial };
            }
            return partial
                ? { text: "Not fully checked", tone: "" }
                : { text: "Nothing blocking", tone: "ok" };
        }
        default:
            return { text: "Ready to start", tone: "" };
    }
}

/** Things to fix or look at, in words: "2 things", "1 thing". */
function things(count: number): string {
    return plural(count, "thing", "things");
}

function incomplete(report: Report): boolean {
    return (
        !report.complete ||
        report.omitted > 0 ||
        Boolean(report.coverageGaps?.length || report.omissions?.length)
    );
}

/** The headline of a report, in plain words. */
export function verdictOf(report: Report): { tone: Tone; heading: string } {
    const counts = countBySeverity(report.findings ?? []);
    if (incomplete(report)) {
        if (counts.high) {
            return {
                tone: "high",
                heading: `Partial review · ${things(counts.high)} to fix before merging`,
            };
        }
        if (counts.medium) {
            return { tone: "med", heading: `Partial review · ${things(counts.medium)} to look at` };
        }
        return { tone: "", heading: "Partial review · Some checks couldn't be done" };
    }
    if (counts.high) {
        return {
            tone: "high",
            heading: `Not ready yet: ${things(counts.high)} to fix before merging`,
        };
    }
    if (counts.medium) {
        return {
            tone: "med",
            heading: `Almost ready: ${things(counts.medium)} to look at before merging`,
        };
    }
    return { tone: "ok", heading: "Nothing blocking: ready for your review" };
}
