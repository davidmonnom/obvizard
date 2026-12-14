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
const { carryTriage, changesSince, findingId, openFindings, pastFindings, sameFinding } =
    await vite.ssrLoadModule("/src/lib/triage.ts");
const { ReviewQueue } = await vite.ssrLoadModule("/src/lib/reviews.ts");
const { draftKey } = await vite.ssrLoadModule("/src/lib/drafts.ts");
const { outcome } = await vite.ssrLoadModule("/src/lib/status.ts");
const { endedGroup, filterCounts, groupDrafts } = await vite.ssrLoadModule("/src/lib/groups.ts");
const { StorageService } = await vite.ssrLoadModule("/test/wails.mjs");

function finding(title, path = "a.py", severity = "high") {
    return {
        kind: "regression",
        severity,
        inDiff: true,
        path,
        line: 1,
        title,
        scenario: "Trigger",
        impact: "Effect",
        pullRequest: "",
    };
}

function report(findings) {
    return { language: "en", summary: "S", complete: true, omitted: 0, sources: [], findings };
}

test("a reworded title in the same file is the same finding, another file is not", () => {
    const before = finding("The cashier can refund an order twice.");
    assert.ok(sameFinding(before, finding("The cashier can refund the order twice")));
    assert.ok(!sameFinding(before, finding("The cashier can refund an order twice.", "b.py")));
    assert.ok(!sameFinding(before, finding("Prices ignore the pricelist quantity rule.")));
    assert.ok(!sameFinding({ ...before, repository: "odoo" }, { ...before, repository: "ent" }));
});

test("changes since the last check list new, gone and kept findings", () => {
    const kept = finding("Kept finding");
    const gone = finding("Gone finding", "gone.py");
    const fresh = finding("Fresh finding", "fresh.py");
    assert.equal(changesSince(undefined, [kept]), undefined);
    const changes = changesSince(pastFindings([kept, gone]), [kept, fresh]);
    assert.deepEqual([...changes.added], [findingId(fresh)]);
    assert.deepEqual(
        changes.fixed.map((past) => past.title),
        ["Gone finding"]
    );
    assert.equal(changes.kept, 1);
});

test("each previous finding continues at most one current finding", () => {
    const one = finding("Refund twice");
    const changes = changesSince(pastFindings([one]), [one, finding("Refund twice again")]);
    assert.equal(changes.kept, 1);
    assert.equal(changes.added.size, 1);
});

test("choices follow a finding to the next check, and are dropped once it is gone", () => {
    const old = finding("Refund twice from the kiosk");
    const gone = finding("Leaks a token", "token.py");
    const triage = { [findingId(old)]: "handled", [findingId(gone)]: "dismissed" };
    const reworded = finding("Refund twice from the kiosk screen");
    assert.deepEqual(carryTriage(triage, pastFindings([old, gone]), [reworded]), {
        [findingId(reworded)]: "handled",
    });
    assert.equal(carryTriage(triage, pastFindings([old, gone]), []), undefined);
    assert.equal(carryTriage(undefined, pastFindings([old]), [reworded]), undefined);
});

test("handled findings no longer count in the sidebar status", () => {
    const fix = finding("Fix me");
    const look = finding("Look at me", "b.py", "medium");
    const run = { status: "done", entries: [], report: report([fix, look]) };
    assert.equal(outcome(run).text, "1 to fix");
    assert.equal(outcome({ ...run, triage: { [findingId(fix)]: "handled" } }).text, "1 to look at");
    const all = { [findingId(fix)]: "handled", [findingId(look)]: "dismissed" };
    assert.deepEqual(outcome({ ...run, triage: all }), {
        text: "All handled",
        tone: "ok",
        partial: false,
    });
    assert.deepEqual(openFindings([fix, look], all), []);
});

test("a choice is saved with the report and survives a reload", async () => {
    const draft = { primary: "https://github.com/acme/app/pull/7" };
    const point = finding("Saved choice");
    const stored = JSON.stringify({ status: "done", entries: [], report: report([point]) });
    const writes = [];
    StorageService.SaveReport = async (...args) => {
        writes.push(args);
        return true;
    };
    const queue = new ReviewQueue(
        [{ ...draft, report: stored, generation: 4 }],
        () => undefined,
        () => undefined
    );
    await queue.setTriage(draft, findingId(point), "handled");
    assert.equal(writes.length, 1);
    assert.equal(writes[0][1], 4);
    const reloaded = new ReviewQueue(
        [{ ...draft, report: writes[0][2], generation: 4 }],
        () => undefined,
        () => undefined
    );
    assert.deepEqual(reloaded.runs.get(draftKey(draft)).triage, {
        [findingId(point)]: "handled",
    });
});

test("a choice that can't be saved is undone with a warning", async () => {
    const draft = { primary: "https://github.com/acme/app/pull/8" };
    const point = finding("Unsaved choice");
    const stored = JSON.stringify({ status: "done", entries: [], report: report([point]) });
    StorageService.SaveReport = async () => false;
    const warnings = [];
    const queue = new ReviewQueue(
        [{ ...draft, report: stored, generation: 2 }],
        () => undefined,
        (text) => warnings.push(text)
    );
    await queue.setTriage(draft, findingId(point), "dismissed");
    await tick();
    assert.equal(queue.runs.get(draftKey(draft)).triage, undefined);
    assert.equal(warnings.length, 1);
});

test("finished checks are grouped by day, newest result first, and can be filtered", () => {
    const now = new Date(2026, 11, 14, 18).getTime();
    const hour = 60 * 60 * 1000;
    assert.equal(endedGroup(now - hour, now), "Today");
    assert.equal(endedGroup(now - 20 * hour, now), "Yesterday");
    assert.equal(endedGroup(now - 4 * 24 * hour, now), "Last 7 days");
    assert.equal(endedGroup(now - 30 * 24 * hour, now), "Earlier");
    assert.equal(endedGroup(undefined, now), "Earlier");

    const drafts = [1, 2, 3].map((n) => ({ primary: `https://github.com/acme/app/pull/${n}` }));
    const done = (findings, ended) => ({
        status: "done",
        entries: [],
        report: report(findings),
        ended,
    });
    const runs = new Map([
        [draftKey(drafts[0]), done([finding("Fix")], now - hour)],
        [draftKey(drafts[1]), done([], now - 2 * hour)],
        [draftKey(drafts[2]), done([finding("Look", "b.py", "medium")], now - 30 * hour)],
    ]);
    const groups = groupDrafts(drafts, "", runs, "all", now);
    assert.deepEqual(
        groups.map((group) => [group.label, group.items.map((item) => item.primary.at(-1))]),
        [
            ["Today", ["1", "2"]],
            ["Yesterday", ["3"]],
        ]
    );
    assert.deepEqual(filterCounts(drafts, "", runs), { all: 3, fix: 1, look: 1, clear: 1 });
    assert.deepEqual(
        groupDrafts(drafts, "", runs, "look", now).flatMap((group) => group.items),
        [drafts[2]]
    );
});
