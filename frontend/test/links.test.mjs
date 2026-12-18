import { after, test } from "node:test";
import assert from "node:assert/strict";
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
const { findingLink, pullLinks } = await vite.ssrLoadModule("/src/lib/pulls.ts");

const pr = "https://github.com/odoo/odoo/pull/310990";
const finding = { pullRequest: pr, path: "addons/pos_sale/a.js", line: 12, kind: "regression" };

test("a finding opens its own line among the changes, or its file, when Go linked it", () => {
    const line = `${pr}/files#diff-abcR12`;
    assert.deepEqual(findingLink({ ...finding, inDiff: true, url: line }), {
        url: line,
        label: "Open this line on GitHub",
    });
    const file = "https://github.com/odoo/odoo/blob/0123/addons/pos_sale/a.js#L12";
    assert.deepEqual(findingLink({ ...finding, inDiff: false, url: file }), {
        url: file,
        label: "Open this file on GitHub",
    });
});

test("reports saved before links open the pull request, and only GitHub is ever opened", () => {
    assert.deepEqual(findingLink({ ...finding, inDiff: true }), {
        url: `${pr}/files`,
        label: "Open on GitHub",
    });
    assert.deepEqual(findingLink({ ...finding, inDiff: false }), {
        url: pr,
        label: "Open the pull request",
    });
    assert.equal(
        findingLink({ ...finding, inDiff: true, url: "https://evil.example/x" }).url,
        `${pr}/files`
    );
});

test("a check shows each page about its pull requests once, and only over HTTPS", () => {
    const runbot = { label: "Runbot", url: "https://runbot.odoo.com/runbot/bundle/master-x" };
    const task = { label: "Task 6742960", url: "https://www.odoo.com/odoo/all-tasks/6742960" };
    const run = {
        report: {
            sources: [
                { repository: "odoo", links: [runbot, task] },
                // The enterprise pull request of the same branch shares the bundle.
                {
                    repository: "enterprise",
                    links: [runbot, { label: "Bad", url: "javascript:x" }],
                },
                { repository: "lib" },
            ],
        },
    };
    assert.deepEqual(pullLinks(run), [runbot, task]);
    assert.deepEqual(pullLinks(undefined), []);
});

test("links read from GitHub replace a pull request's saved ones, which stand in until then", () => {
    const pr = "https://github.com/odoo/odoo/pull/310990";
    const ent = "https://github.com/odoo/enterprise/pull/142921";
    const live = {
        label: "Runbot",
        url: "https://runbot.odoo.com/runbot/bundle/odoo-dev:master-x",
    };
    const saved = { label: "Runbot", url: "https://runbot.odoo.com/runbot/bundle/master-x" };
    const task = { label: "Task 6742960", url: "https://www.odoo.com/odoo/all-tasks/6742960" };
    const run = {
        report: {
            sources: [
                { repository: "odoo", pullUrl: pr, links: [saved] },
                { repository: "enterprise", pullUrl: ent, links: [saved, task] },
            ],
        },
    };
    // No check yet: what GitHub says is enough.
    assert.deepEqual(pullLinks(undefined, { [pr]: [live, task] }), [live, task]);
    // Never two links to one build: GitHub's replace the saved ones of each pull request it answered for.
    assert.deepEqual(pullLinks(run, { [pr]: [live, task], [ent]: [live, task] }), [live, task]);
    // The enterprise links are on their way (an empty list): its saved ones wait, never two Runbot.
    assert.deepEqual(pullLinks(run, { [pr]: [live], [ent]: [] }), [live]);
    // GitHub failed for the enterprise pull request alone: its saved task stands in, its build
    // doesn't show twice even under another address.
    assert.deepEqual(pullLinks(run, { [pr]: [live] }), [live, task]);
    // GitHub can't be reached: the report's links still show.
    assert.deepEqual(pullLinks(run), [saved, task]);
});
