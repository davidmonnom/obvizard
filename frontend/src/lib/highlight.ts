import typescript from "highlight.js/lib/languages/typescript";
import hljs from "highlight.js/lib/core";
import javascript from "highlight.js/lib/languages/javascript";
import python from "highlight.js/lib/languages/python";
import xml from "highlight.js/lib/languages/xml";

hljs.registerLanguage("javascript", javascript);
hljs.registerLanguage("python", python);
hljs.registerLanguage("typescript", typescript);
hljs.registerLanguage("xml", xml);

const fileLanguages: Record<string, string> = {
    js: "javascript",
    mjs: "javascript",
    py: "python",
    ts: "typescript",
    xml: "xml",
    html: "xml",
};

/** Only return markup produced by Highlight.js, which escapes the source text. */
export function highlight(path: string, text: string) {
    const extension = path.split(".").at(-1)?.toLowerCase() ?? "";
    if (!Object.hasOwn(fileLanguages, extension)) {
        return;
    }
    const language = fileLanguages[extension]!;
    return { __html: hljs.highlight(text, { language, ignoreIllegals: true }).value };
}
