import { useQuery } from "@tanstack/react-query";
import { WorkspaceService } from "../../bindings/obvizard/internal/app";
import { useShell, useVersion } from "../app";
import { Icon } from "../ui/icon";

interface Tool {
    name: string;
    description: string;
}

/** The first sentence says what a tool does; the rest is detail for the assistant. */
function splitDescription(description: string): [string, string] {
    const end = description.indexOf(". ");
    return end < 0
        ? [description, ""]
        : [description.slice(0, end + 1), description.slice(end + 2).trim()];
}

/** One tool: its name and what it does, unfolding to the rest of its description if it has one. */
function ToolRow({ tool }: { tool: Tool }) {
    const [summary, details] = splitDescription(tool.description);
    const line = (
        <>
            <code className="about-name">{tool.name}</code>
            <span className="about-summary">{summary}</span>
        </>
    );
    if (!details) {
        return <li className="about-tool about-line">{line}</li>;
    }
    return (
        <li className="about-tool">
            <details>
                <summary className="about-line">
                    {line}
                    <Icon name="chevron" size={14} className="about-chevron" />
                </summary>
                <p className="about-details">{details}</p>
            </details>
        </li>
    );
}

/**
 * What the assistant can use during a check: its own read-only tools, those Obvizard serves and
 * those added for some repositories. Go describes them all, so this list can't fall behind.
 */
export function About() {
    const { settings } = useShell();
    const version = useVersion();
    const { data, error } = useQuery({
        queryKey: ["assistantTools"],
        queryFn: () => WorkspaceService.AssistantTools(),
        enabled: settings,
        staleTime: Infinity,
    });

    return (
        <section className="settings-card" aria-labelledby="about-title">
            <header className="card-header-row">
                <div>
                    <h2 id="about-title">About</h2>
                    <p>The assistant only reads during a check. These are all its tools.</p>
                </div>
                {version && <span className="about-version">{`Obvizard v${version}`}</span>}
            </header>
            {error && (
                <p className="field-status" data-kind="error" role="alert">
                    Obvizard couldn't list the tools.
                </p>
            )}
            {(data ?? []).map((group) => {
                const tools = group.tools ?? [];
                return (
                    <section className="about-group" key={group.title} aria-label={group.title}>
                        <header className="about-group-head">
                            <h3>
                                {group.title} <span className="section-count">{tools.length}</span>
                            </h3>
                            <p>{group.note}</p>
                        </header>
                        <ul className="about-tools">
                            {tools.map((tool) => (
                                <ToolRow key={tool.name} tool={tool} />
                            ))}
                        </ul>
                    </section>
                );
            })}
        </section>
    );
}
