import { Browser } from "@wailsio/runtime";
import { highlight } from "../lib/highlight";
import { type Block, type Inline, parseMarkdown } from "../lib/markdown";

/** A file name for each language Highlight.js knows here, as it highlights by extension. */
const languageFiles: Record<string, string> = {
    js: "a.js",
    javascript: "a.js",
    ts: "a.ts",
    typescript: "a.ts",
    py: "a.py",
    python: "a.py",
    xml: "a.xml",
    html: "a.html",
};

function Inlines({ inlines }: { inlines: Inline[] }) {
    return inlines.map((inline, index) => {
        switch (inline.kind) {
            case "code":
                return <code key={index}>{inline.text}</code>;
            case "strong":
                return <strong key={index}>{inline.text}</strong>;
            case "em":
                return <em key={index}>{inline.text}</em>;
            case "link":
                return (
                    <a
                        key={index}
                        href={inline.href}
                        title={inline.href}
                        onClick={(event) => {
                            event.preventDefault();
                            void Browser.OpenURL(inline.href);
                        }}
                    >
                        {inline.text}
                    </a>
                );
            default:
                return inline.text;
        }
    });
}

function Code({ language, text }: { language: string; text: string }) {
    const file = Object.hasOwn(languageFiles, language) ? languageFiles[language]! : "";
    // Highlight.js escapes the code: its markup is the only HTML used here.
    const markup = file ? highlight(file, text) : undefined;
    return (
        <pre className="markdown-code">
            {markup ? <code dangerouslySetInnerHTML={markup} /> : <code>{text}</code>}
        </pre>
    );
}

function BlockView({ block }: { block: Block }) {
    switch (block.kind) {
        case "heading": {
            // Headings stay small: an answer sits inside a page with its own titles.
            const Tag = block.level <= 2 ? "h3" : "h4";
            return (
                <Tag>
                    <Inlines inlines={block.inlines} />
                </Tag>
            );
        }
        case "list": {
            const items = block.items.map((item, index) => (
                <li key={index}>
                    <Inlines inlines={item} />
                </li>
            ));
            return block.ordered ? <ol start={block.start}>{items}</ol> : <ul>{items}</ul>;
        }
        case "quote":
            return (
                <blockquote>
                    <Inlines inlines={block.inlines} />
                </blockquote>
            );
        case "code":
            return <Code language={block.language} text={block.text} />;
        default:
            return (
                <p>
                    <Inlines inlines={block.inlines} />
                </p>
            );
    }
}

/** An answer written in Markdown, rendered without any HTML from the answer itself. */
export function Markdown({ text }: { text: string }) {
    return (
        <div className="markdown">
            {parseMarkdown(text).map((block, index) => (
                <BlockView key={index} block={block} />
            ))}
        </div>
    );
}
