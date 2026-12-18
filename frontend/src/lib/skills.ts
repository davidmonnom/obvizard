import { WorkspaceService } from "../../bindings/obvizard/internal/app";
import type { Skill } from "../../bindings/obvizard/internal/review";

/** The skills of the folder chosen in Settings, read again for each approval: none without a folder. */
export async function loadSkills(folder: string, signal: AbortSignal): Promise<Skill[]> {
    if (!folder.trim()) {
        return [];
    }
    const request = WorkspaceService.Skills(folder);
    signal.addEventListener("abort", () => void request.cancel(), { once: true });
    const skills = await request;
    if (signal.aborted) {
        throw new DOMException("Skills cancelled", "AbortError");
    }
    return skills ?? [];
}

/** The skills whose name, description or folder contains every word of the filter, case ignored. */
export function filterSkills(skills: readonly Skill[], filter: string): readonly Skill[] {
    const words = filter.toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) {
        return skills;
    }
    return skills.filter((skill) => {
        const text = `${skill.name} ${skill.description} ${skill.path}`.toLowerCase();
        return words.every((word) => text.includes(word));
    });
}

/** The paths to approve: in the folder's order, only those it still holds. None means all of them. */
export function approvedSkills(skills: readonly Skill[], chosen: ReadonlySet<string>): string[] {
    return skills.filter((skill) => chosen.has(skill.path)).map((skill) => skill.path);
}

/** "All 25 skills" when none or every one is ticked, "odoo-pos only" or "3 of 25 skills". */
export function describeChoice(skills: readonly Skill[], chosen: ReadonlySet<string>): string {
    const picked = skills.filter((skill) => chosen.has(skill.path));
    if (!picked.length || picked.length === skills.length) {
        return skills.length === 1 ? "The only skill" : `All ${skills.length} skills`;
    }
    return picked.length === 1
        ? `${picked[0]!.name} only`
        : `${picked.length} of ${skills.length} skills`;
}
