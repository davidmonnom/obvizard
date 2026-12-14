/**
 * The small part of Markdown an assistant writes in a chat: paragraphs, headings, lists, quotes,
 * fenced code, inline code, bold, italics and links. The result is data, rendered as React
 * elements: answers can quote untrusted repository content, so nothing becomes HTML.
 */

export type Inline =
    | { kind: "text" | "code" | "strong" | "em"; text: string }
    | { kind: "link"; text: string; href: string };

export type Block =
    | { kind: "paragraph" | "quote"; inlines: Inline[] }
    | { kind: "heading"; level: number; inlines: Inline[] }
    | { kind: "list"; ordered: boolean; start: number; items: Inline[][] }
    | { kind: "code"; language: string; text: string };

/** Only links to GitHub open: the code under review lives there, and nothing else is trusted. */
export function safeLink(href: string): string | undefined {
    try {
        const url = new URL(href);
        return url.protocol === "https:" && url.hostname === "github.com" ? url.href : undefined;
    } catch {
        return undefined;
    }
}

const fence = /^\s{0,3}(`{3,}|~{3,})\s*([\w+#.-]*)/;
const heading = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const bullet = /^\s{0,3}[-*+]\s+(.*)$/;
const numbered = /^\s{0,3}(\d{1,9})[.)]\s+(.*)$/;
const quote = /^\s{0,3}>\s?(.*)$/;
const rule = /^\s{0,3}([-*_])(\s*\1){2,}\s*$/;

export function parseMarkdown(source: string): Block[] {
    const lines = source.replace(/\r\n?/g, "\n").split("\n");
    const blocks: Block[] = [];
    let paragraph: string[] = [];

    function closeParagraph() {
        if (paragraph.length) {
            blocks.push({ kind: "paragraph", inlines: parseInline(paragraph.join("\n")) });
            paragraph = [];
        }
    }

    for (let index = 0; index < lines.length; index++) {
        const line = lines[index]!;
        const opening = fence.exec(line);
        if (opening) {
            closeParagraph();
            const marker = opening[1]!;
            const code: string[] = [];
            // An unclosed fence runs to the end, as it does while an answer streams in.
            while (++index < lines.length && !lines[index]!.trimStart().startsWith(marker)) {
                code.push(lines[index]!);
            }
            blocks.push({
                kind: "code",
                language: opening[2]!.toLowerCase(),
                text: code.join("\n"),
            });
            continue;
        }
        if (!line.trim() || rule.test(line)) {
            closeParagraph();
            continue;
        }
        const title = heading.exec(line);
        if (title) {
            closeParagraph();
            blocks.push({
                kind: "heading",
                level: title[1]!.length,
                inlines: parseInline(title[2]!),
            });
            continue;
        }
        if (quote.test(line)) {
            closeParagraph();
            const quoted: string[] = [];
            for (; index < lines.length && quote.test(lines[index]!); index++) {
                quoted.push(quote.exec(lines[index]!)![1]!);
            }
            index--;
            blocks.push({ kind: "quote", inlines: parseInline(quoted.join("\n")) });
            continue;
        }
        const item = bullet.exec(line) ?? numbered.exec(line);
        if (item) {
            closeParagraph();
            const ordered = !bullet.test(line);
            const pattern = ordered ? numbered : bullet;
            const items: string[] = [];
            for (; index < lines.length; index++) {
                const next = lines[index]!;
                const match = pattern.exec(next);
                if (match) {
                    items.push(match.at(-1)!);
                } else if (next.trim() && /^\s+/.test(next) && items.length) {
                    // An indented line continues the item above it.
                    items[items.length - 1] += "\n" + next.trim();
                } else {
                    break;
                }
            }
            index--;
            blocks.push({
                kind: "list",
                ordered,
                start: ordered ? Number(numbered.exec(line)![1]) : 1,
                items: items.map((text) => parseInline(text)),
            });
            continue;
        }
        paragraph.push(line);
    }
    closeParagraph();
    return blocks;
}

/** Inline code first, as nothing inside it is formatting; then links, bold and italics. */
const inlinePattern =
    /(`+)([\s\S]*?[^`])\1(?!`)|\[([^\]\n]+)\]\(([^)\s]+)\)|\*\*([^*\n][\s\S]*?)\*\*|__([^_\n][\s\S]*?)__|(?<![\w*])\*([^*\s][^*\n]*?)\*(?!\w)|(?<!\w)_([^_\s][^_\n]*?)_(?!\w)/g;

export function parseInline(source: string): Inline[] {
    const inlines: Inline[] = [];
    let last = 0;
    const push = (inline: Inline) => {
        const previous = inlines.at(-1);
        if (inline.kind === "text" && previous?.kind === "text") {
            previous.text += inline.text;
        } else if (inline.text) {
            inlines.push(inline);
        }
    };
    for (const match of source.matchAll(inlinePattern)) {
        push({ kind: "text", text: source.slice(last, match.index) });
        last = match.index + match[0].length;
        const [, , code, label, href, strong, strongAlt, em, emAlt] = match;
        if (code !== undefined) {
            push({ kind: "code", text: code.replace(/^ (.*) $/s, "$1") });
        } else if (label !== undefined) {
            const safe = safeLink(href!);
            push(safe ? { kind: "link", text: label, href: safe } : { kind: "text", text: label });
        } else if (strong !== undefined || strongAlt !== undefined) {
            push({ kind: "strong", text: (strong ?? strongAlt)! });
        } else {
            push({ kind: "em", text: (em ?? emAlt)! });
        }
    }
    push({ kind: "text", text: source.slice(last) });
    return inlines;
}
