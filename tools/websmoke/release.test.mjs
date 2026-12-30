import assert from "node:assert/strict";
import test from "node:test";
import { compareScreens } from "./release-bloom.mjs";
import { progressSteps } from "./episode-update.mjs";

function frame() {
    const width = 1280, height = 720;
    const data = Buffer.alloc(width * height * 4);
    const set = (x, y, color) => data.writeUInt32BE(color, (y * width + x) * 4);
    return { data, width, height, set };
}

function capture(bloom, top = 290) {
    const menu = frame(), world = frame();
    for (let x = 470; x < 810; x++) {
        menu.set(x, top, 0x586375ff);
        menu.set(x, top + 187, 0x586375ff);
    }
    for (let y = top; y < top + 188; y++) {
        menu.set(470, y, 0x586375ff);
        menu.set(809, y, 0x586375ff);
    }
    menu.set(663, 450, 0x1e242eff);
    world.set(663, 450, bloom ? 0x090909ff : 0x000000ff);
    return { menu, world };
}

test("Pause moves during entry and stays opaque over the lantern halo", () => {
    for (const top of [266, 290]) {
        const result = compareScreens(capture(true, top), capture(false, top));
        assert.deepEqual(result.menu, [470, top, 810, top + 188]);
        assert.equal(result.haloPixels, 1);
        assert.equal(result.menuCoveredPixels, 1);
    }
});

test("an incomplete frame, a changed menu pixel or absent Bloom fails the comparison", () => {
    const on = capture(true), off = capture(false);
    assert.throws(() => compareScreens(off, off), /no halo/);
    on.menu.set(663, 450, 0x1e242fff);
    assert.throws(() => compareScreens(on, off), /Bloom changed the menu/);
    off.menu.set(564, 290, 0);
    assert.throws(() => compareScreens(on, off), /missing top border/);
    assert.throws(() => compareScreens(on, { ...off, menu: frame() }), /missing Foundry Pause border/);
});

test("installation progress rejects errors, gaps in telemetry and backtracking", () => {
    const valid = [{received:10}, {received:20}, {received:30}];
    assert.deepEqual(progressSteps(valid), [10, 20, 30]);
    for (const bad of [{error:"transfer"}, {}, {received:10}, {received:9}, {received:12.5}]) {
        assert.throws(() => progressSteps([valid[0], bad, valid[2]]), assert.AssertionError);
    }
});
