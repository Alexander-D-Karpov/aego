import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import fs from "node:fs";
import { test } from "node:test";
import { exactBenchmarkMetrics, requiredCIBaselineErrors, requiredCIGateOptionErrors, requiredCIMeasurementErrors } from "./bench-baseline.mjs";

const config = { gpu: "swiftshader", warmup: 120, frames: 600, dpr: 1, maxdpr: null };
function valid() {
    return {
        meta: { gpu: "swiftshader", viewport: "1280x720", dpr: 1, maxdpr: null,
                warmup: 120, frames: 600, measurementOnly: false },
        results: { chromium: { browser: "chromium",
            runs: Array.from({length: 5}, () => ({frames: 600, renderer: "ANGLE SwiftShader", errors: []})),
            summary: { drawsPerFrame: 19, frameBytesPerFrame: 367,
                bridge: {calls: 250, draws: 19, bufferUploads: 8, bufferKB: 3,
                         texUploads: 0, texKB: 0, programs: 15, targets: 7},
                samples: {gaps: [16.7], work: [2]} },
        } },
    };
}

test("a complete CI benchmark baseline is accepted", () => {
    assert.deepEqual(requiredCIBaselineErrors(valid(), ["chromium"], config), []);
});

test("historical and current workload baselines remain complete and independently pinned", () => {
    const cases = [
        ["./bench-stage12-baseline.json", "9bcc3363b068d4552a82e5fae81c3f133c26e0366d62ddb39878ca10334916a7"],
        ["./bench-platformer-head-baseline.json", "15eaf504785fb0b4c4468ee18a52a7fee4a6060dcce3091ceab64f2f38d6bea5"],
        ["./bench-site-demo-baseline.json", "1c0112634b1dda865be0900710864a5821649bcccb3637badda2c3216c1b735f"],
        ["./bench-site-hud-baseline.json", "617e45e45470f3e33d806156226079ecfedce30e26d24a8c8a3e991916628644"],
        ["./bench-site-hud-progress-baseline.json", "a79879fc4838a0a7ba25a5aa90230bbd1e10731f547d8121e60350bf227040b2"],
        ["./bench-site-responsive-baseline.json", "5338484020720a07a573b42d09725b3cd7eb4dd9af8bb6c10aa644b936d3ad48"],
        ["./bench-site-scout-baseline.json", "702080f36fbd905e25158ddc2da8c203b6ae4eeea61e1e42b67cce6ae611f9be"],
        ["./bench-site-scout-progress-baseline.json", "485e803e8af0ce22d7ff7fe21129c2bf409b5d64a1749ce68ee8aab9f4416934"],
    ];
    for (const [file, expected] of cases) {
        const raw = fs.readFileSync(new URL(file, import.meta.url));
        assert.equal(createHash("sha256").update(raw).digest("hex"), expected, file);
        assert.deepEqual(requiredCIBaselineErrors(JSON.parse(raw).swiftshader, ["chromium"], config), [], file);
    }
});

test("both fixed HUDs save the same buffer bytes and retain every other renderer count", () => {
    const get = (obj, path) => path.split(".").reduce((value, key) => value[key], obj);
    const read = name => JSON.parse(fs.readFileSync(new URL(`./bench-site-${name}-baseline.json`, import.meta.url))).swiftshader.results.chromium;
    for (const [name, bytes] of [["hud", 2500797], ["scout", 2504957], ["responsive", 2380622]]) {
        const old = read(name === "responsive" ? "scout" : name).summary;
        const current = read(name === "responsive" ? name : name + "-progress");
        const receipts = current.runs[0].receipts;
        for (const path of ["game.wasm", "manifest.aetext"]) assert.match(receipts[path], /^[a-f0-9]{64}$/);
        assert.equal(current.runs.length, 5);
        for (const sample of current.runs) {
            assert.deepEqual(sample.receipts, receipts);
            for (const metric of exactBenchmarkMetrics) {
                const expected = metric === "bridge.bufferKB" ? bytes / 600 / 1024 : get(old, metric);
                assert.equal(get(sample, metric), expected, name + " " + metric);
                assert.equal(get(current.summary, metric), expected, name + " " + metric);
            }
        }
        if (name !== "responsive") assert.equal(Math.round(old.bridge.bufferKB * 600 * 1024) - bytes, 31202);
        assert.ok(current.summary.frameBytesPerFrame <= old.frameBytesPerFrame);
    }
});

test("missing, incompatible and partial baselines fail closed", () => {
    assert(requiredCIBaselineErrors(null, ["chromium"], config).length > 0);
    const wrongMode = valid(); wrongMode.meta.gpu = "hardware";
    assert(requiredCIBaselineErrors(wrongMode, ["chromium"], config).length > 0);
    const missingBrowser = valid(); delete missingBrowser.results.chromium;
    assert(requiredCIBaselineErrors(missingBrowser, ["chromium"], config).length > 0);
    const tooFew = valid(); tooFew.results.chromium.runs.pop();
    assert(requiredCIBaselineErrors(tooFew, ["chromium"], config).length > 0);
    const wrongRenderer = valid(); wrongRenderer.results.chromium.runs[0].renderer = "Intel";
    assert(requiredCIBaselineErrors(wrongRenderer, ["chromium"], config).length > 0);
    const missingCounter = valid(); delete missingCounter.results.chromium.summary.bridge.draws;
    assert(requiredCIBaselineErrors(missingCounter, ["chromium"], config).length > 0);
    const invalidBytes = valid(); invalidBytes.results.chromium.summary.frameBytesPerFrame = NaN;
    assert(requiredCIBaselineErrors(invalidBytes, ["chromium"], config).length > 0);
    const missingSamples = valid(); missingSamples.results.chromium.summary.samples.work = [];
    assert(requiredCIBaselineErrors(missingSamples, ["chromium"], config).length > 0);
    assert(requiredCIBaselineErrors(valid(), ["chromium"], {...config, frames: 601}).length > 0);
});

test("CI cannot update its baseline, disable profiling, or omit all browsers", () => {
    assert.deepEqual(requiredCIGateOptionErrors({ browsers: "chromium" }), []);
    assert(requiredCIGateOptionErrors({ "update-baseline": "true" }).length > 0);
    assert(requiredCIGateOptionErrors({ profile: "false" }).length > 0);
    assert(requiredCIGateOptionErrors({ browsers: "" }).length > 0);
});

test("CI requires a complete measurement and profile on the requested renderer", () => {
    const actual = valid().results;
    actual.chromium.summary.allocs = {frames: 600, frameObjects: 0, sites: []};
    const options = {gpu: "swiftshader", frames: 600, runs: 5};
    assert.deepEqual(requiredCIMeasurementErrors(actual, ["chromium"], options), []);
    assert(requiredCIMeasurementErrors({}, ["chromium"], options).length > 0);
    const partial = structuredClone(actual); partial.chromium.runs.pop();
    assert(requiredCIMeasurementErrors(partial, ["chromium"], options).length > 0);
    const wrongRenderer = structuredClone(actual); wrongRenderer.chromium.runs[0].renderer = "Intel";
    assert(requiredCIMeasurementErrors(wrongRenderer, ["chromium"], options).length > 0);
    const wrongFrames = structuredClone(actual); wrongFrames.chromium.runs[0].frames = 599;
    assert(requiredCIMeasurementErrors(wrongFrames, ["chromium"], options).length > 0);
    const missingMetric = structuredClone(actual); delete missingMetric.chromium.summary.frameBytesPerFrame;
    assert(requiredCIMeasurementErrors(missingMetric, ["chromium"], options).length > 0);
    const missingProfile = structuredClone(actual); delete missingProfile.chromium.summary.allocs;
    assert(requiredCIMeasurementErrors(missingProfile, ["chromium"], options).length > 0);
    const badProfile = structuredClone(actual); badProfile.chromium.summary.allocs.frames = 599;
    assert(requiredCIMeasurementErrors(badProfile, ["chromium"], options).length > 0);
});
