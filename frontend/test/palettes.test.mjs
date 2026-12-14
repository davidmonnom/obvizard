import { after, test } from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

const vite = await createServer({
    configFile: false,
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    optimizeDeps: { noDiscovery: true },
});
after(() => vite.close());
const { accentFrom, defaultAccent, palettes } = await vite.ssrLoadModule("/src/lib/palettes.ts");

test("six palettes, Arcane included, none of the retired ones", () => {
    assert.deepEqual(
        palettes.map((palette) => palette.id),
        ["gold", "arcane", "midnight", "ocean", "fuchsia", "graphite"]
    );
});

test("a saved accent is kept, a retired one moves to its successor", () => {
    assert.equal(accentFrom("arcane"), "arcane");
    assert.equal(accentFrom("lagoon"), "ocean");
    assert.equal(accentFrom("rose"), "fuchsia");
    assert.equal(accentFrom("mocha"), "gold");
    assert.equal(accentFrom("purple"), defaultAccent);
    assert.equal(accentFrom(undefined), defaultAccent);
});
