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
const { carryTriage, changesSince, findingId, openFindings, pastFindings, sameFinding } =
    await vite.ssrLoadModule("/src/lib/triage.ts");
const { ReviewQueue } = await vite.ssrLoadModule("/src/lib/reviews.ts");
const { draftKey } = await vite.ssrLoadModule("/src/lib/drafts.ts");
const { outcome } = await vite.ssrLoadModule("/src/lib/status.ts");
const { endedGroup, groupDrafts } = await vite.ssrLoadModule("/src/lib/groups.ts");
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

/** A check as the backend saved it at launch `generation`. */
function saved(draft, generation, findings, extra = {}) {
    const run = { status: "done", entries: [], generation, previous: null, ...extra };
    return { ...draft, generation, run: { ...run, report: report(findings) }, triage: null };
}

test("a choice is saved against its report and survives a reload", async () => {
    const draft = { primary: "https://github.com/acme/app/pull/7" };
    const point = finding("Saved choice");
    const writes = [];
    StorageService.SaveTriage = async (...args) => {
        writes.push(args);
        return true;
    };
    const queue = new ReviewQueue([saved(draft, 4, [point])], () => undefined, 160);
    const before = queue.runs.get(draftKey(draft));
    await queue.setTriage(draft, findingId(point), "handled");
    assert.deepEqual(writes, [[draft, 4, { [findingId(point)]: "handled" }]]);
    // The run shown before the choice is as it was.
    assert.equal(before.triage, undefined);
    const reloaded = new ReviewQueue(
        [{ ...saved(draft, 4, [point]), triage: { generation: 4, choices: writes[0][2] } }],
        () => undefined,
        160
    );
    assert.deepEqual(reloaded.runs.get(draftKey(draft)).triage, {
        [findingId(point)]: "handled",
    });
    assert.equal(writes.length, 1);
    await queue.setTriage(draft, findingId(point), undefined);
    assert.deepEqual(writes[1], [draft, 4, {}]);
    assert.equal(queue.runs.get(draftKey(draft)).triage, undefined);
});

test("choices made on the report before are carried to the new one, and saved against it", async () => {
    const draft = { primary: "https://github.com/acme/app/pull/9" };
    const old = finding("Refund is applied twice");
    const reworded = finding("The refund is applied twice");
    const writes = [];
    StorageService.SaveTriage = async (...args) => {
        writes.push(args);
        return true;
    };
    const queue = new ReviewQueue(
        [
            {
                ...saved(draft, 5, [reworded, finding("New")], {
                    previous: [{ title: old.title, path: old.path }],
                }),
                triage: {
                    generation: 4,
                    choices: { [findingId(old)]: "handled", gone: "dismissed" },
                },
            },
        ],
        () => undefined,
        160
    );
    const carried = { [findingId(reworded)]: "handled" };
    assert.deepEqual(queue.runs.get(draftKey(draft)).triage, carried);
    await tick();
    assert.equal(writes.length, 1);
    const [target, generation, choices] = writes[0];
    assert.equal(draftKey(target), draftKey(draft));
    assert.equal(generation, 5);
    assert.deepEqual(choices, carried);
});

test("a choice that can't be saved is undone with a warning", async () => {
    const draft = { primary: "https://github.com/acme/app/pull/8" };
    const point = finding("Unsaved choice");
    StorageService.SaveTriage = async () => false;
    const warnings = [];
    const queue = new ReviewQueue([saved(draft, 2, [point])], (text) => warnings.push(text), 160);
    await queue.setTriage(draft, findingId(point), "dismissed");
    await tick();
    assert.equal(queue.runs.get(draftKey(draft)).triage, undefined);
    assert.equal(warnings.length, 1);
});

test("finished checks are grouped by day, newest result first", () => {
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
    const groups = groupDrafts(drafts, "", runs, now);
    assert.deepEqual(
        groups.map((group) => [group.label, group.items.map((item) => item.primary.at(-1))]),
        [
            ["Today", ["1", "2"]],
            ["Yesterday", ["3"]],
        ]
    );

    // A pull request just added has no check yet: it waits above everything else.
    const added = [...drafts, { primary: "https://github.com/acme/app/pull/4" }];
    runs.set(draftKey(drafts[1]), { status: "running", entries: [] });
    assert.deepEqual(
        groupDrafts(added, "", runs, now).map((group) => [
            group.label,
            group.items.map((item) => item.primary.at(-1)),
        ]),
        [
            ["Not started", ["4"]],
            ["In progress", ["2"]],
            ["Today", ["1"]],
            ["Yesterday", ["3"]],
        ]
    );
});
