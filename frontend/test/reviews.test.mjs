import { after, test } from "node:test";
import assert from "node:assert/strict";
import { setImmediate as tick } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { createServer } from "vite";

const stub = fileURLToPath(new URL("./wails.mjs", import.meta.url));
const vite = await createServer({
    configFile: false,
    define: { __APP_VERSION__: JSON.stringify("test") },
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
    resolve: {
        alias: [
            { find: "@wailsio/runtime", replacement: stub },
            { find: /^(?:\.\.\/)+bindings\/obvizard\/internal\/app$/, replacement: stub },
        ],
    },
});
after(() => vite.close());
const { ReviewQueue } = await vite.ssrLoadModule("/src/lib/reviews.ts");
const { addDraft, draftKey, restoreDrafts } = await vite.ssrLoadModule("/src/lib/drafts.ts");
const { pairLabel, draftRepositories } = await vite.ssrLoadModule("/src/lib/pulls.ts");
const { reportMarkdown } = await vite.ssrLoadModule("/src/lib/report.ts");
const { initialEffort, effortName, levels } = await vite.ssrLoadModule("/src/lib/effort.ts");
const { ReviewService, StorageService, Events } = await vite.ssrLoadModule("/test/wails.mjs");

const draft = { primary: "https://github.com/acme/app/pull/42" };
const key = draftKey(draft);
const report = { summary: "Current", sources: [], findings: [], complete: true, omitted: 0 };
const finding = {
    kind: "regression",
    severity: "medium",
    repository: "app",
    path: "a.js",
    line: 42,
    scenario: "Trigger",
    impact: "Effect",
    title: "Test",
};

test("effort defaults to Quick and respects the saved check level", () => {
    assert.deepEqual(levels.map(effortName), ["Quick", "Standard", "Thorough"]);
    assert.equal(initialEffort(undefined), "low");
    assert.equal(initialEffort("unknown"), "low");
    for (const level of levels) {
        assert.equal(initialEffort(level), level);
    }
});

test("a rejected citation stays visible alongside a medium finding in a paired review", () => {
    const md = reportMarkdown(
        {
            ...report,
            complete: false,
            findings: [finding],
            omitted: 1,
            omissions: [
                { repository: "other", path: "a.js", line: 2, reason: "Citation unavailable" },
            ],
        },
        { ...draft, companion: "https://github.com/acme/other/pull/1" }
    );
    assert.match(md, /^## Partial review .*1 thing to look at/);
    assert.match(md, /app\/a.js:42/);
    assert.match(md, /other\/a.js:2.*Citation unavailable/);
    assert.doesNotMatch(md, /Almost ready/);
});

test("Markdown preserves gaps, legacy counts and incomplete reviews with no reason", () => {
    for (const [extra, expected] of [
        [
            { coverageGaps: ["Missing archive"], findings: [{ ...finding, severity: "high" }] },
            /Missing archive/,
        ],
        [{ omitted: 3 }, /3 points were left out/],
        [{}, /without saying why/],
    ]) {
        const md = reportMarkdown({ ...report, complete: false, ...extra }, draft);
        assert.match(md, /^## Partial review/);
        assert.match(md, expected);
    }
    assert.doesNotMatch(reportMarkdown(report, draft), /Partial review|couldn't check/);
});

function setup(saved = [], existing = []) {
    const starts = [],
        writes = [],
        warnings = [];
    Object.assign(ReviewService, {
        ReviewJobs: async () => existing,
        StartReview: async (request) => {
            starts.push(request);
        },
        ForgetReview: async () => {},
        CancelReview: async () => {
            throw new Error("offline");
        },
    });
    StorageService.SaveReport = async (_, generation, value) => {
        writes.push({ generation, value: JSON.parse(value) });
        return true;
    };
    const queue = new ReviewQueue(
        saved,
        () => {},
        (warning) => warnings.push(warning)
    );
    const disconnect = queue.connect();
    const start = () => queue.enqueue(draft, { agent: "codex" }, "high", {});
    const job = (status, generation = 1) => ({
        ...draft,
        jobId: starts.at(-1).jobId,
        generation,
        status,
        entries: [],
        effort: "high",
        ...(status === "done" ? { report } : {}),
    });
    return {
        queue,
        disconnect,
        start,
        job,
        starts,
        writes,
        warnings,
        run: () => queue.runs.get(key),
    };
}

test("stop waits for registration and terminal confirmation, blocking a second launch", async () => {
    const { queue, start, starts, job, run } = setup();
    const registration = Promise.withResolvers();
    ReviewService.StartReview = (request) => {
        starts.push(request);
        return registration.promise;
    };
    const reply = Promise.withResolvers();
    let called = false;
    ReviewService.CancelReview = () => {
        called = true;
        return reply.promise;
    };
    start();
    const pending = queue.cancel(key);
    await tick();
    assert.equal(called, false);
    registration.resolve();
    await tick();
    assert.equal(called, true);
    Events.emit("review:state", job("running"));
    start();
    assert.equal(starts.length, 1);
    assert.equal(run().status, "stopping");
    assert.equal(queue.hasActiveJobs(), true);
    reply.resolve(job("cancelled"));
    await pending;
    assert.equal(run().status, "cancelled");
    assert.equal(queue.hasActiveJobs(), false);
});

test("a failed stop resynchronizes and permits retry without unlocking the draft", async () => {
    const { queue, start, job, run } = setup();
    start();
    ReviewService.ReviewJobs = async () => [job("running")];
    await queue.cancel(key);
    assert.equal(run().status, "running");
    assert.equal(run().stopFailed, true);
    assert.equal(queue.hasActiveJobs(), true);
    ReviewService.CancelReview = async () => job("cancelled");
    await queue.cancel(key);
    assert.equal(run().status, "cancelled");
});

test("completion racing with stop is saved once and stale events cannot revive the run", async () => {
    const { queue, start, job, run, writes } = setup();
    start();
    const previous = job("cancelled");
    ReviewService.CancelReview = async () => {
        Events.emit("review:state", job("done"));
        return job("done");
    };
    await queue.cancel(key);
    assert.equal(run().status, "done");
    assert.equal(writes.length, 1);
    start();
    Events.emit("review:state", job("done", 2));
    await tick();
    Events.emit("review:state", previous);
    Events.emit("review:state", { ...previous, status: "done", report });
    await tick();
    assert.equal(run().status, "done");
    assert.deepEqual(
        writes.map((w) => w.generation),
        [1, 2]
    );
});

test("a rejected stale save never publishes the old report", async () => {
    const { start, job, run, warnings } = setup();
    StorageService.SaveReport = async () => false;
    StorageService.Load = async () => ({
        reviews: [{ ...draft, generation: 2, report: JSON.stringify(report) }],
    });
    start();
    Events.emit("review:state", { ...job("done"), report: { ...report, summary: "Old" } });
    assert.equal(run().report, undefined);
    await tick();
    assert.equal(run().report.summary, "Current");
    assert.equal(warnings.length, 1);
});

test("only the persisted generation reconnects after reload", async () => {
    const old = { ...draft, generation: 1, jobId: "old", status: "done", report };
    const current = { ...draft, generation: 2, jobId: "new", status: "running", effort: "high" };
    const { run, writes } = setup([{ ...draft, generation: 2, report: "" }], [old, current]);
    await tick();
    assert.equal(run().status, "running");
    assert.equal(run().effort, "high");
    assert.equal(writes.length, 0);
});

test("disconnecting stops progress and ignores an outstanding reload", async () => {
    const job = { ...draft, generation: 1, jobId: "late", status: "running" };
    const { run, disconnect } = setup([{ ...draft, generation: 1, report: "" }], [job]);
    disconnect();
    Events.emit("review:state", job);
    await tick();
    assert.equal(run(), undefined);
});

test("a broken report does not prevent other checks from opening", () => {
    const broken = { primary: "https://github.com/acme/app/pull/43" };
    const { run, queue } = setup([
        { ...broken, report: JSON.stringify({ ...report, findings: [null] }) },
        { ...draft, report: JSON.stringify(report) },
    ]);
    assert.equal(queue.runs.get(draftKey(broken)), undefined);
    assert.equal(run().report.summary, "Current");
});

test("a preview must match both requested pull requests in order", async () => {
    const { preview } = await vite.ssrLoadModule("/src/lib/preview.ts");
    const pair = { ...draft, companion: "https://github.com/acme/other/pull/2" };
    const pulls = [{ url: pair.primary }, { url: pair.companion }];
    const signal = new AbortController().signal;
    ReviewService.PreviewReview = async () => ({ pulls, contextRepository: "acme/extra" });
    assert.equal((await preview(pair, signal)).context, undefined);
    await assert.rejects(preview(draft, signal), /confirm the repositories/);
    pulls.reverse();
    await assert.rejects(preview(pair, signal), /confirm the repositories/);
});

test("closing the preview cancels IPC and discards a late response", async () => {
    const { preview } = await vite.ssrLoadModule("/src/lib/preview.ts");
    const controller = new AbortController();
    const response = Promise.withResolvers();
    let cancelled = false;
    response.promise.cancel = () => {
        cancelled = true;
    };
    ReviewService.PreviewReview = () => response.promise;
    const pending = preview(draft, controller.signal);
    controller.abort();
    response.resolve({ pulls: [{ url: draft.primary }] });
    await assert.rejects(pending, { name: "AbortError" });
    assert.equal(cancelled, true);
});

test("search matches the second pull request by URL, title and branch", async () => {
    const { matchesSearch } = await vite.ssrLoadModule("/src/lib/groups.ts");
    const pair = { ...draft, companion: "https://github.com/acme/other/pull/2" };
    const source = { pullUrl: pair.companion, title: "Handle refunds", branch: "stable" };
    const run = { report: { sources: [source] } };
    assert.ok(matchesSearch(pair.companion + "/files", pair, run));
    assert.ok(matchesSearch("stable REFUNDS", pair, run));
    assert.equal(matchesSearch(pair.companion + "0", pair, run), false);
});

test("the React report shows coverage gaps and escapes code excerpts", async () => {
    const { createElement } = await import("react");
    const { renderToStaticMarkup } = await import("react-dom/server");
    const { AppContext } = await vite.ssrLoadModule("/src/app.ts");
    const { ReportView } = await vite.ssrLoadModule("/src/review/report.tsx");
    const excerpt = [{ line: 42, kind: "added", text: "<em>source</em>" }];
    const partial = {
        ...report,
        language: "en",
        complete: false,
        coverageGaps: ["Archive missing"],
        findings: [{ ...finding, path: "a.xml", excerpt }],
    };
    const html = renderToStaticMarkup(
        createElement(
            AppContext,
            { value: {} },
            createElement(ReportView, {
                report: partial,
                run: { status: "done", entries: [] },
                onTriage: () => undefined,
            })
        )
    );
    assert.match(html, /Partial review/);
    assert.match(html, /Archive missing/);
    assert.match(html, /&lt;/);
    assert.doesNotMatch(html, /<em>source/);
});

test("a check can read several related pull requests from different repositories", () => {
    const app = "https://github.com/acme/app/pull/1";
    const plugins = "https://github.com/acme/plugins/pull/2";
    const themes = "https://github.com/acme/themes/pull/3";
    const group = { primary: app, companion: `${plugins} ${themes}` };

    // Separate checks of the same pull requests are absorbed into the new one.
    assert.deepEqual(
        addDraft([{ primary: plugins }, { primary: "https://github.com/acme/x/pull/9" }], app, [
            plugins,
            themes,
        ]),
        [group, { primary: "https://github.com/acme/x/pull/9" }]
    );
    // A combined check can grow, but not lose part of itself to another one.
    const pair = { primary: app, companion: plugins };
    assert.deepEqual(addDraft([pair], app, [plugins, themes]), [group]);
    assert.throws(() => addDraft([pair], themes, [plugins]), /already checked together/);
    assert.throws(
        () => addDraft([], app, [plugins, "https://github.com/other/plugins/pull/5"]),
        /different repositories/
    );
    assert.throws(() => addDraft([], app, [plugins, plugins]), /only be added once/);
    const many = ["b", "c", "d", "e", "f"].map((name) => `https://github.com/acme/${name}/pull/1`);
    assert.throws(() => addDraft([], app, many), /at most 5/);

    assert.equal(pairLabel(group), "app #1, plugins #2 and themes #3");
    assert.equal(draftRepositories(group), "app + plugins + themes");
    // Saved checks read back as they were; a broken list keeps only the primary pull request.
    assert.deepEqual(restoreDrafts([group, { primary: app, companion: `${plugins} not-a-link` }]), [
        group,
        { primary: app },
    ]);
});
