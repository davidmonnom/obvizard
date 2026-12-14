import { Clipboard } from "@wailsio/runtime";
import type { Finding, Report } from "../../bindings/obvizard/internal/review";
import type { Draft } from "./drafts";
import { shortNameOf } from "./assistant";
import { describeConsumption, isConsumption } from "./consumption";
import { draftUrls } from "./pulls";
import { kindLabels, severityLabels, severityOf, severityOrder, verdictOf } from "./status";

/** Findings in the order they are numbered: what to fix first. */
export function ordered(report: Report): Finding[] {
    const findings = report.findings ?? [];
    return severityOrder.flatMap((level) =>
        findings.filter((finding) => severityOf(finding) === level)
    );
}

interface Limitation {
    location?: string;
    message: string;
    count: number;
}

/** The page and the clipboard must disclose the same missing checks. */
export function limitations(report: Report): Limitation[] {
    const reasons: Limitation[] = (report.coverageGaps ?? []).map((message) => ({
        message,
        count: 1,
    }));
    for (const omission of report.omissions ?? []) {
        const path = [omission.repository, omission.path].filter(Boolean).join("/");
        const location = path && omission.line ? `${path}:${omission.line}` : path;
        reasons.push({ location, message: `Left out: ${omission.reason}`, count: 1 });
    }
    // Older reports only recorded the number of unverified citations.
    const remaining = report.omitted - (report.omissions?.length ?? 0);
    if (remaining > 0) {
        const message =
            remaining === 1
                ? "1 point was left out because Obvizard couldn't confirm it in the code."
                : `${remaining} points were left out because Obvizard couldn't confirm them in the code.`;
        reasons.push({ message, count: remaining });
    }
    if (!reasons.length && !report.complete) {
        reasons.push({
            message:
                "The assistant said the check was incomplete without saying why. Check again for more detail.",
            count: 1,
        });
    }
    return reasons;
}

function reference(finding: Finding, multiple: boolean): string {
    const prefix = multiple && finding.repository ? finding.repository + "/" : "";
    return `\`${prefix}${finding.path}:${finding.line}\``;
}

/** A finding as Markdown, ready to paste in a GitHub review. */
export function reviewComment(finding: Finding, multiple: boolean): string {
    const level = severityOf(finding);
    return [
        `**${finding.title}**${level ? ` (${severityLabels[level]})` : ""}`,
        reference(finding, multiple),
        "",
        `**What happens:** ${finding.scenario}`,
        "",
        `**Why it matters:** ${finding.impact}`,
    ].join("\n");
}

/** The whole report as Markdown: verdict, summary, findings and what couldn't be checked. */
export function reportMarkdown(report: Report, draft: Draft): string {
    const multiple = Boolean(draft.companion) || (report.sources?.length ?? 0) > 1;
    const reader = shortNameOf(report.agent ?? "Claude Code") ?? "The assistant";
    const lines = [
        `## ${verdictOf(report).heading}`,
        "",
        draftUrls(draft).join("\n"),
        "",
        `${reader}'s summary: ${report.summary.trim()}`,
    ];
    const points = ordered(report);
    if (points.length) {
        lines.push("", "### Things to look at");
        points.forEach((finding, index) => {
            const level = severityOf(finding);
            const labels = [
                level && severityLabels[level],
                finding.kind && kindLabels[finding.kind],
            ]
                .filter(Boolean)
                .join(" · ");
            lines.push(
                "",
                `${index + 1}. **${finding.title}**${labels ? ` (${labels})` : ""} ${reference(finding, multiple)}`,
                `   - What happens: ${finding.scenario}`,
                `   - Why it matters: ${finding.impact}`
            );
        });
    }
    const reasons = limitations(report);
    if (reasons.length) {
        lines.push("", "### What we couldn't check", "");
        for (const { location, message } of reasons) {
            lines.push(location ? `- \`${location}\` ${message}` : `- ${message}`);
        }
    }
    const usage = isConsumption(report.usage?.total) ? describeConsumption(report.usage.total) : "";
    if (usage) {
        lines.push("", `_${reader} used ${usage}._`);
    }
    return lines.join("\n");
}

export async function copyText(text: string): Promise<void> {
    try {
        await Clipboard.SetText(text);
    } catch {
        await navigator.clipboard.writeText(text);
    }
}
