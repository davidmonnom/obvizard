import { WorkspaceService } from "../../bindings/obvizard/internal/app";
import type { SkillOption as Skill, SkillRef } from "../../bindings/obvizard/internal/review";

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

/**
 * The paths to approve: in the folder's order, only those it still holds. None means all of them,
 * and so does every one ticked: the check then reads the folder as it is, like with none.
 */
export function approvedSkills(skills: readonly Skill[], chosen: ReadonlySet<string>): string[] {
    const picked = skills.filter((skill) => chosen.has(skill.path)).map((skill) => skill.path);
    return picked.length === skills.length ? [] : picked;
}

/**
 * The skills that go with the ticked ones without being ticked, as their guides point to them, and
 * to what those point to: each with the name of the ticked skill that brings it.
 */
export function pointedSkills(
    skills: readonly Skill[],
    chosen: ReadonlySet<string>
): ReadonlyMap<string, string> {
    const byPath = new Map(skills.map((skill) => [skill.path, skill]));
    const pointed = new Map<string, string>();
    for (const skill of skills) {
        if (!chosen.has(skill.path)) {
            continue;
        }
        const queue = [...(skill.needs ?? [])];
        for (let path = queue.shift(); path !== undefined; path = queue.shift()) {
            if (chosen.has(path) || pointed.has(path) || !byPath.has(path)) {
                continue;
            }
            pointed.set(path, skill.name);
            queue.push(...(byPath.get(path)!.needs ?? []));
        }
    }
    return pointed;
}

/**
 * "All 25 skills" when none or every one is ticked, "odoo-pos only" or "3 of 25 skills", and the
 * skills they point to: "odoo-review and 3 it points to".
 */
export function describeChoice(skills: readonly Skill[], chosen: ReadonlySet<string>): string {
    const picked = skills.filter((skill) => chosen.has(skill.path));
    if (!picked.length || picked.length === skills.length) {
        return skills.length === 1 ? "The only skill" : `All ${skills.length} skills`;
    }
    const pointed = pointedSkills(skills, chosen).size;
    if (picked.length === 1) {
        return pointed
            ? `${picked[0]!.name} and ${pointed} it points to`
            : `${picked[0]!.name} only`;
    }
    const count = `${picked.length} of ${skills.length} skills`;
    return pointed ? `${count} and ${pointed} they point to` : count;
}

/** The skills a check was approved with, then those they pointed to: "odoo-review, with odoo-security". */
export function chosenSkillNames(skills: readonly SkillRef[]): string {
    const named = (needed: boolean) =>
        skills
            .filter((skill) => Boolean(skill.needed) === needed)
            .map((skill) => skill.name)
            .join(", ");
    const pointed = named(true);
    return pointed ? `${named(false)}, with ${pointed}` : named(false);
}
