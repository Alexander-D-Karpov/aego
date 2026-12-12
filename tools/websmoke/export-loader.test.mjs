import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const loader = readFileSync(new URL("../../app/export/web/loader.js", import.meta.url), "utf8");
const index = { wasm: 3, manifest: { path: "manifest", size: 1 }, files: [{ path: "world.aepak", size: 2 }] };

function launch({ listing = index, responses = {}, run = () => {} } = {}) {
    let finish;
    const finished = new Promise(resolve => { finish = resolve; });
    const elements = Object.create(null);
    const document = {
        documentElement: { dataset: {} },
        addEventListener() {},
        getElementById(id) {
            return elements[id] ??= {
                addEventListener() {}, hidden: true, isConnected: true, style: {},
                classList: { add() {}, remove() {}, contains() { return false; } },
                set textContent(value) { if (id === "error") finish(value); },
            };
        },
    };
    const calls = [];
    const context = vm.createContext({
        document, performance, AbortController, setTimeout, clearTimeout, TextDecoder, Uint8Array,
        fetch: async (url, { signal, headers }) => {
            calls.push(url);
            if (url.startsWith("data/files.json")) return new Response(JSON.stringify(listing));
            const path = url.split("?")[0];
            if (Object.hasOwn(responses, path)) return responses[path](signal, headers);
            return new Response(new Uint8Array({ "game.wasm": 3, "data/manifest": 1, "data/world.aepak": 2 }[path]));
        },
        WebAssembly: { instantiate: async () => ({ instance: {} }) },
        Go: class { async run() { await run(context); finish("running"); } },
    });
    vm.runInContext(loader, context);
    return { calls, finished, context };
}

test("passes decoded files with exact sizes to the web player", async () => {
    const { finished } = launch({ run(context) {
        assert.equal(context.aegoData.manifest.length, 1);
        assert.equal(context.aegoData.files["world.aepak"].length, 2);
    } });
    assert.equal(await finished, "running");
});

for (const length of [1, 3]) {
    test("rejects archive of length " + length + " and cancels pending runtime", async () => {
        let aborted = false;
        const { finished, context } = launch({ responses: {
            "data/world.aepak": () => new Response(new Uint8Array(length)),
            "game.wasm": signal => new Promise((_, reject) => signal.addEventListener("abort", () => {
                aborted = true;
                reject(new DOMException("aborted", "AbortError"));
            })),
        } });
        assert.match(await finished, /world.aepak.*unexpected download size/);
        assert.equal(aborted, true);
        assert.equal(context.aegoData, undefined);
    });
}

test("rejects invalid sizes before requesting any payload", async () => {
    const { calls, finished } = launch({ listing: { ...index, wasm: -1 } });
    assert.match(await finished, /Invalid web export index/);
    assert.equal(calls.length, 1);
});

test("shows Go runtime rejection in the startup UI", async () => {
    const { finished } = launch({ run() { throw new Error("runtime rejected"); } });
    assert.equal(await finished, "runtime rejected");
});

const archive = { path: "ab".repeat(32) + ".aepak", size: 12, range: true };
for (const mode of ["range", "full", "wrong offset"]) {
    test("on-demand archive response " + mode, async () => {
        const requests = [];
        const { finished } = launch({
            listing: { ...index, files: [archive] },
            responses: { ["data/" + archive.path]: (_, headers) => {
                requests.push(headers.Range);
                const bytes = Uint8Array.from({ length: archive.size }, (_, i) => i);
                if (mode === "full") return new Response(bytes);
                const [, start, end] = /bytes=(\d+)-(\d+)/.exec(headers.Range).map(Number);
                return new Response(bytes.slice(start, end + 1), { status: 206, headers: {
                    "Content-Range": `bytes ${mode === "range" ? start : 0}-${end}/${bytes.length}`,
                } });
            } },
            async run(context) {
                assert.deepEqual(requests, []);
                const read = context.aegoData.readArchive;
                if (mode === "wrong offset") {
                    await assert.rejects(read(3, 2), /invalid Content-Range/);
                    return;
                }
                assert.deepEqual([...await read(3, 2)], [3, 4]);
                assert.deepEqual([...await read(9, 3)], [9, 10, 11]);
                assert.deepEqual(requests, mode === "full" ? ["bytes=3-4"] : ["bytes=3-4", "bytes=9-11"]);
            },
        });
        assert.equal(await finished, "running");
    });
}
