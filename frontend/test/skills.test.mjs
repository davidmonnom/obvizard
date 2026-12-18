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
const { approvedSkills, describeChoice, filterSkills, loadSkills } =
    await vite.ssrLoadModule("/src/lib/skills.ts");
const { WorkspaceService } = await vite.ssrLoadModule("/test/wails.mjs");

const skills = [
    {
        path: "odoo-pos/SKILL.md",
        name: "odoo-pos",
        description: "Point of Sale frontend and backend",
    },
    { path: "odoo-review/SKILL.md", name: "odoo-review", description: "Review Odoo addon code" },
    { path: "pptx/SKILL.md", name: "pptx", description: "Slide decks" },
];

test("the filter matches every word in the name, description or folder", () => {
    assert.equal(filterSkills(skills, "  ").length, 3);
    assert.deepEqual(
        filterSkills(skills, "ODOO sale").map((skill) => skill.name),
        ["odoo-pos"]
    );
    assert.deepEqual(
        filterSkills(skills, "odoo").map((skill) => skill.name),
        ["odoo-pos", "odoo-review"]
    );
    assert.equal(filterSkills(skills, "nothing").length, 0);
});

test("the approval lists the skills ticked in the folder's order, none meaning all", () => {
    const chosen = new Set(["pptx/SKILL.md", "odoo-pos/SKILL.md", "gone/SKILL.md"]);
    assert.deepEqual(approvedSkills(skills, chosen), ["odoo-pos/SKILL.md", "pptx/SKILL.md"]);
    assert.deepEqual(approvedSkills(skills, new Set()), []);
    assert.equal(describeChoice(skills, chosen), "2 of 3 skills");
    assert.equal(describeChoice(skills, new Set(["odoo-review/SKILL.md"])), "odoo-review only");
    // Nothing ticked reads every skill, like ticking them all.
    assert.equal(describeChoice(skills, new Set()), "All 3 skills");
    assert.equal(
        describeChoice(skills, new Set(skills.map((skill) => skill.path))),
        "All 3 skills"
    );
    assert.equal(describeChoice(skills.slice(0, 1), new Set()), "The only skill");
});

test("no folder means no skills, without asking Go", async () => {
    WorkspaceService.Skills = () => assert.fail("the folder was read");
    assert.deepEqual(await loadSkills(" ", new AbortController().signal), []);
    let cancelled = false;
    WorkspaceService.Skills = (folder) => {
        assert.equal(folder, "/skills");
        const request = Promise.resolve(null);
        request.cancel = () => (cancelled = true);
        return request;
    };
    assert.deepEqual(await loadSkills("/skills", new AbortController().signal), []);
    const controller = new AbortController();
    const pending = loadSkills("/skills", controller.signal);
    controller.abort();
    await assert.rejects(pending, { name: "AbortError" });
    assert.equal(cancelled, true);
    delete WorkspaceService.Skills;
});
