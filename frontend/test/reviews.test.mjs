import { after, test } from "node:test";
import assert from "node:assert/strict";
import { setImmediate as tick } from "node:timers/promises";
import { fileURLToPath } from "node:url";
import { createServer } from "vite";

const stub = fileURLToPath(new URL("./wails.mjs", import.meta.url));
const vite = await createServer({
    configFile: false,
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

// A check as the backend saved it.
const savedRun = { status: "done", entries: [], report, previous: null };

function setup(saved = [], existing = [], journalEntries = 160) {
    const starts = [],
        forgotten = [],
        warnings = [];
    Object.assign(ReviewService, {
        ReviewJobs: async () => existing,
        StartReview: async (request) => {
            starts.push(request);
        },
        ForgetReview: async (jobId) => {
            forgotten.push(jobId);
        },
        CancelReview: async () => {
            throw new Error("offline");
        },
    });
    const queue = new ReviewQueue(saved, (warning) => warnings.push(warning), journalEntries);
    const disconnect = queue.connect();
    const start = () => queue.enqueue(draft, { agent: "codex" }, "high", {});
    const job = (status, generation = 1) => ({
        ...draft,
        jobId: starts.at(-1).jobId,
        generation,
        status,
        entries: [],
        effort: "high",
        previous: null,
        ...(status === "done" ? { report } : {}),
    });
    return {
        queue,
        disconnect,
        start,
        job,
        starts,
        forgotten,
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

test("completion racing with stop ends the check once and stale events cannot revive the run", async () => {
    const { queue, start, job, run, forgotten, starts } = setup();
    start();
    const previous = job("cancelled");
    ReviewService.CancelReview = async () => {
        Events.emit("review:state", job("done"));
        return job("done");
    };
    await queue.cancel(key);
    assert.equal(run().status, "done");
    assert.deepEqual(forgotten, [starts[0].jobId]);
    start();
    Events.emit("review:state", job("done", 2));
    await tick();
    Events.emit("review:state", previous);
    Events.emit("review:state", { ...previous, status: "done", report });
    await tick();
    assert.equal(run().status, "done");
    assert.equal(run().generation, 2);
    assert.deepEqual(
        forgotten,
        starts.map((request) => request.jobId)
    );
});

test("a report the backend discarded as superseded is never published", async () => {
    const { start, job, run, warnings } = setup();
    StorageService.Load = async () => ({
        reviews: [{ ...draft, generation: 2, run: { ...savedRun, generation: 2 }, triage: null }],
    });
    start();
    Events.emit("review:state", {
        ...job("done"),
        superseded: true,
        report: { ...report, summary: "Old" },
    });
    assert.equal(run().report, undefined);
    await tick();
    assert.equal(run().report.summary, "Current");
    assert.equal(warnings.length, 1);
});

test("only the persisted generation reconnects after reload", async () => {
    const old = { ...draft, generation: 1, jobId: "old", status: "done", report };
    const current = { ...draft, generation: 2, jobId: "new", status: "running", effort: "high" };
    const { run, forgotten } = setup([{ ...draft, generation: 2, run: null }], [old, current]);
    await tick();
    assert.equal(run().status, "running");
    assert.equal(run().effort, "high");
    assert.equal(forgotten.length, 0);
});

test("a report the backend couldn't save is shown, and saved again after a reload", async () => {
    const { start, job, run, warnings, forgotten, queue } = setup();
    start();
    const unsaved = { ...job("done"), saveError: "Couldn't save it." };
    Events.emit("review:state", unsaved);
    Events.emit("review:state", unsaved);
    assert.equal(run().report.summary, "Current");
    assert.deepEqual(warnings, ["Couldn't save it."]);
    // The backend keeps the report: the page doesn't let go of the check.
    assert.equal(forgotten.length, 0);
    assert.equal(queue.hasActiveJobs(), false);

    const retried = [];
    const reloaded = setup([{ ...draft, generation: 1, run: null, triage: null }], [unsaved]);
    ReviewService.RetrySave = async (jobId) => {
        retried.push(jobId);
        return { ...unsaved, saveError: "" };
    };
    await tick();
    await tick();
    assert.deepEqual(retried, [unsaved.jobId]);
    assert.equal(reloaded.run().report.summary, "Current");
    assert.deepEqual(reloaded.forgotten, [unsaved.jobId]);
    assert.equal(reloaded.warnings.length, 0);
});

test("every change publishes new runs and leaves the published ones as they were", async () => {
    const { queue, start, job, run } = setup();
    let changes = 0;
    const unsubscribe = queue.subscribe(() => changes++);
    const empty = queue.getSnapshot();
    start();
    const queued = queue.getSnapshot();
    assert.notEqual(queued, empty);
    assert.equal(empty.size, 0);
    Events.emit("review:state", job("running"));
    const running = run();
    Events.emit("review:progress", {
        jobId: job("running").jobId,
        stage: "setup",
        message: "Checking",
        at: 1,
    });
    assert.equal(run().entries.length, 1);
    assert.notEqual(run(), running);
    assert.equal(running.entries.length, 0);
    assert.equal(queued.get(key).status, "queued");
    assert.equal(queue.getSnapshot(), queue.getSnapshot());
    assert.equal(changes, 3);
    unsubscribe();
    Events.emit("review:state", job("done"));
    await tick();
    assert.equal(changes, 3);
    assert.equal(run().status, "done");
});

test("a check keeps as many progress messages as the backend does", () => {
    const { start, job, run } = setup([], [], 2);
    start();
    Events.emit("review:state", job("running"));
    for (const message of ["one", "two", "three"]) {
        Events.emit("review:progress", {
            jobId: job("running").jobId,
            stage: "assistant",
            message,
            at: 1,
        });
    }
    assert.deepEqual(
        run().entries.map((entry) => entry.message),
        ["two", "three"]
    );
});

test("disconnecting stops progress and ignores an outstanding reload", async () => {
    const job = { ...draft, generation: 1, jobId: "late", status: "running" };
    const { run, disconnect } = setup([{ ...draft, generation: 1, run: null }], [job]);
    disconnect();
    Events.emit("review:state", job);
    await tick();
    assert.equal(run(), undefined);
});

test("a check whose saved report can't be read opens without it, next to the others", () => {
    const broken = { primary: "https://github.com/acme/app/pull/43" };
    const { run, queue } = setup([
        { ...broken, generation: 1, run: null, triage: null },
        { ...draft, generation: 2, run: savedRun, triage: null },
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
    const { FeedbackContext, ShellContext } = await vite.ssrLoadModule("/src/app.ts");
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
            FeedbackContext,
            { value: {} },
            createElement(
                ShellContext,
                { value: {} },
                createElement(ReportView, {
                    report: partial,
                    run: { status: "done", entries: [] },
                    onTriage: () => undefined,
                })
            )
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
