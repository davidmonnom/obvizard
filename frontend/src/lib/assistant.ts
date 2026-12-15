import { Kind } from "../../bindings/obvizard/internal/agent";

/** The coding assistants Obvizard can ask to read the code. */
export type Assistant = Kind.KindClaude | Kind.KindCodex;

export const names: Record<Assistant, { name: string; short: string; provider: string }> = {
    [Kind.KindClaude]: { name: "Claude Code", short: "Claude", provider: "Anthropic" },
    [Kind.KindCodex]: { name: "Codex", short: "Codex", provider: "OpenAI" },
};

export function isAssistant(value: unknown): value is Assistant {
    return value === Kind.KindClaude || value === Kind.KindCodex;
}

/** "Claude Code" or "Codex": the program. */
export function assistantName(assistant: Assistant): string {
    return names[assistant].name;
}

/** "Claude" or "Codex": the one reading, in sentences. */
export function assistantShortName(assistant: Assistant): string {
    return names[assistant].short;
}

/** The one-line notice under the choice of assistant in Settings: what is sent, and to whom. */
export function sharingReminder(agent: Assistant): string {
    return `Your guidelines, PR details and code excerpts go to ${names[agent].provider}. Only check code you're allowed to share.`;
}

export function sharingNotice(agent: Assistant): string {
    const { name, provider } = names[agent];
    return `${name} sends your guidelines, PR details, commit messages and code excerpts to ${provider}. Only check code you're allowed to share with ${provider}.`;
}

/** The short name for a program name saved with a report, such as "Claude Code". */
export function shortNameOf(name: string | undefined): string | undefined {
    return Object.values(names).find((entry) => entry.name === name)?.short ?? name;
}
