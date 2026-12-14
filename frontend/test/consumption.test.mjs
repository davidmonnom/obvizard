import { after, test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { createServer } from "vite";

const stub = fileURLToPath(new URL("./wails.mjs", import.meta.url));
const vite = await createServer({
    configFile: false,
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    resolve: { alias: [{ find: "@wailsio/runtime", replacement: stub }] },
});
after(() => vite.close());
const { compactCount, compareWithOthers, describeConsumption, isConsumption, relativeChange } =
    await vite.ssrLoadModule("/src/lib/consumption.ts");
const { reportMarkdown } = await vite.ssrLoadModule("/src/lib/report.ts");

const used = (input, output, extra = {}) => ({
    inputTokens: input,
    outputTokens: output,
    durationMs: 0,
    ...extra,
});
const usage = (tokens, tools) => ({
    review: used(tokens, 0),
    total: used(tokens, 0),
    tools,
    history: tools,
});

test("token counts read at a glance", () => {
    assert.deepEqual([950, 9400, 412_300, 1_240_000].map(compactCount), [
        "950",
        "9.4k",
        "412k",
        "1.2M",
    ]);
});

test("a consumption names only what the assistant reported", () => {
    const check = used(412_000, 9_000, {
        cachedInputTokens: 380_000,
        turns: 31,
        toolCalls: 40,
        obvizardToolCalls: 14,
        durationMs: 372_000,
        costUsd: 1.2,
    });
    assert.equal(
        describeConsumption(check),
        "412k tokens read (380k from cache) · 9k written · 31 turns · 14 of 40 tool calls to Obvizard's tools · 6 min 12 s · about $1.20 at list prices"
    );
    assert.equal(describeConsumption(check, false).includes("$"), false);
    assert.equal(describeConsumption(used(10, 5)), "10 tokens read · 5 written");
    assert.equal(describeConsumption(undefined), "");
    assert.equal(isConsumption({ inputTokens: "1" }), false);
    assert.equal(isConsumption(null), false);
});

test("comparisons say how much more or less a check read", () => {
    assert.equal(relativeChange(460, 1000), "54% fewer tokens");
    assert.equal(relativeChange(1300, 1000), "30% more tokens");
    assert.equal(relativeChange(2500, 1000), "2.5× the tokens");
    assert.equal(relativeChange(1020, 1000), "about as many tokens");
    assert.equal(relativeChange(10, 0), "");
});

test("checks with and without tools are compared only when both exist", () => {
    const own = usage(400, true);
    assert.deepEqual(compareWithOthers(own, [usage(900, true), usage(1100, true)]), {
        others: { median: 1000, count: 2 },
        withTools: undefined,
        withoutTools: undefined,
    });
    assert.deepEqual(
        compareWithOthers(own, [usage(900, false), usage(1100, false), usage(600, true)]),
        {
            others: { median: 900, count: 3 },
            withTools: { median: 500, count: 2 },
            withoutTools: { median: 1000, count: 2 },
        }
    );
    assert.deepEqual(compareWithOthers(own, []), {
        others: undefined,
        withTools: undefined,
        withoutTools: undefined,
    });
});

test("the Markdown report ends with what the check used", () => {
    const report = {
        language: "en",
        agent: "Codex",
        summary: "Fine.",
        complete: true,
        findings: [],
        sources: [],
        omitted: 0,
        usage: usage(5000, true),
    };
    const draft = { primary: "https://github.com/acme/app/pull/1" };
    assert.match(reportMarkdown(report, draft), /\n\n_Codex used 5k tokens read\._$/);
    assert.equal(reportMarkdown({ ...report, usage: undefined }, draft).includes(" used "), false);
});
