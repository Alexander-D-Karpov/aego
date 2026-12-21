import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import vm from "node:vm";

const source = await readFile(new URL("../gendocs/site/static/loader.js", import.meta.url), "utf8");

test("Try retries an early runtime exit and falls back from streaming compilation", async () => {
    let starts = 0, byteCompiles = 0;
    const pending = new Map();
    const host = {
        URL, Response, setTimeout, clearTimeout,
        location: { href: "https://example.test/docs/" },
        document: {
            querySelector: () => null,
            createElement: () => ({}),
            head: { appendChild: script => script.onload() },
        },
        requestAnimationFrame: fn => queueMicrotask(fn),
        fetch: async () => new Response("module"),
        WebAssembly: {
            instantiateStreaming: async () => { throw new Error("unexpected MIME"); },
            instantiate: async () => { byteCompiles++; return { instance: {} }; },
        },
        Go: class {
            run() {
                if (++starts === 1) {
                    this._scheduledTimeouts = pending;
                    pending.set(1, setTimeout(() => assert.fail("resumed exited Try"), 30));
                    return Promise.resolve();
                }
                host.docs = { call() {} };
                host.ready();
                return new Promise(() => {});
            }
        }
    };
    vm.runInNewContext(source, host);
    const boot = () => host.aegoRuntime("try", "docs.wasm", "ready", "docs");
    await assert.rejects(boot(), /runtime exited/);
    assert.equal(pending.size, 0);
    assert.equal(host.ready, undefined);
    assert.equal(await boot(), host.docs);
    assert.equal(await boot(), host.docs);
    assert.equal(byteCompiles, 2);
});

test("a runtime that stops after ready releases its cached API and can restart", async () => {
    let stop, calls = 0;
    const events = [];
    const host = {
        URL, Response, setTimeout, clearTimeout,
        location: {href: "https://example.test/"},
        document: {
            querySelector: () => null,
            createElement: () => ({}),
            head: {appendChild: script => script.onload()},
            dispatchEvent: event => events.push(event),
        },
        CustomEvent: class { constructor(type, {detail}) { this.type = type; this.detail = detail; } },
        requestAnimationFrame: fn => queueMicrotask(fn),
        fetch: async () => new Response("module"),
        WebAssembly: {instantiate: async () => ({instance: {}})},
        Go: class {
            run() {
                host.docs = {generation: ++calls};
                host.ready();
                return new Promise((_, reject) => { stop = reject; });
            }
        }
    };
    vm.runInNewContext(source, host);
    const boot = () => host.aegoRuntime("try", "docs.wasm", "ready", "docs");
    const original = await boot();
    stop(new Error("lost runtime"));
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(host.docs, undefined);
    assert.equal(events.length, 1);
    assert.equal(events[0].type, "aego-runtime-exit");
    assert.equal(events[0].detail.runtime, original);
    assert.equal(events[0].detail.message, "lost runtime");
    assert.equal((await boot()).generation, 2);
});
