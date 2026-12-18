import { useState } from "react";
import type { SkillOption as Skill } from "../../bindings/obvizard/internal/review";
import { describeChoice, filterSkills, pointedSkills } from "../lib/skills";
import { Icon } from "../ui/icon";

/** Past this many skills, a filter helps to find one. */
const filterFrom = 6;

/**
 * The skills of the folder chosen in Settings, to tick those this check reads: with none ticked, it
 * reads them all. All and Clear act on the skills the filter shows, so "pos", then All, picks
 * every skill about the point of sale. A ticked skill brings the skills it points to: they show
 * with its name.
 */
export function SkillPicker({
    id,
    skills,
    chosen,
    onChange,
}: {
    id: string;
    skills: readonly Skill[];
    chosen: ReadonlySet<string>;
    onChange: (chosen: ReadonlySet<string>) => void;
}) {
    const [filter, setFilter] = useState("");
    const shown = filterSkills(skills, filter);
    const pointed = pointedSkills(skills, chosen);

    function toggle(path: string, on: boolean) {
        const next = new Set(chosen);
        if (on) {
            next.add(path);
        } else {
            next.delete(path);
        }
        onChange(next);
    }

    function setShown(on: boolean) {
        const next = new Set(chosen);
        for (const skill of shown) {
            if (on) {
                next.add(skill.path);
            } else {
                next.delete(skill.path);
            }
        }
        onChange(next);
    }

    return (
        <div className="skill-picker">
            <div className="skill-picker-head">
                {skills.length > filterFrom && (
                    <span className="skill-filter">
                        <Icon name="search" size={14} />
                        <input
                            type="search"
                            value={filter}
                            spellCheck={false}
                            placeholder="Filter skills"
                            aria-label="Filter skills"
                            aria-controls={id + "-list"}
                            onChange={(event) => setFilter(event.target.value)}
                        />
                    </span>
                )}
                <span className="skill-count" aria-live="polite">
                    {describeChoice(skills, chosen)}
                </span>
                {skills.length > 1 && (
                    <span className="skill-bulk">
                        <button
                            type="button"
                            className="text-button"
                            disabled={
                                !shown.length || shown.every((skill) => chosen.has(skill.path))
                            }
                            aria-label={filter ? "Tick every skill shown" : "Tick every skill"}
                            onClick={() => setShown(true)}
                        >
                            All
                        </button>
                        <button
                            type="button"
                            className="text-button"
                            disabled={!shown.some((skill) => chosen.has(skill.path))}
                            aria-label={filter ? "Untick every skill shown" : "Untick every skill"}
                            onClick={() => setShown(false)}
                        >
                            Clear
                        </button>
                    </span>
                )}
            </div>
            <ul className="skill-list" id={id + "-list"} aria-label="Skills">
                {shown.map((skill) => (
                    <li key={skill.path}>
                        <label
                            className={
                                pointed.has(skill.path) ? "skill-option pointed" : "skill-option"
                            }
                            title={skill.path}
                        >
                            <input
                                type="checkbox"
                                checked={chosen.has(skill.path)}
                                onChange={(event) => toggle(skill.path, event.target.checked)}
                            />
                            <span className="skill-box" aria-hidden="true">
                                <Icon name="check" size={12} />
                            </span>
                            <span className="skill-text">
                                <span className="skill-name">
                                    {skill.name}
                                    {pointed.has(skill.path) && (
                                        <span className="skill-pointed">
                                            {` · with ${pointed.get(skill.path)!}`}
                                        </span>
                                    )}
                                </span>
                                {skill.description && (
                                    <span className="skill-description">{skill.description}</span>
                                )}
                            </span>
                        </label>
                    </li>
                ))}
                {!shown.length && <li className="skill-empty">No skill matches “{filter}”.</li>}
            </ul>
        </div>
    );
}
