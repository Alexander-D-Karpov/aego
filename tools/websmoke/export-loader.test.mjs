import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const loader = readFileSync(new URL("../../app/export/web/loader.js", import.meta.url), "utf8");
const index = { wasm: 3, manifest: { path: "manifest", size: 1 }, files: [{ path: "world.aepak", size: 2 }] };

function launch({ listing = index, responses = {}, run = () => {}, navigator } = {}) {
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
        navigator, document, performance, AbortController, setTimeout, clearTimeout, TextDecoder, Uint8Array,
        fetch: async (url, { signal, headers, cache }) => {
            calls.push(url);
            if (url.startsWith("data/files.json")) return new Response(JSON.stringify(listing));
            const path = url.split("?")[0];
            if (Object.hasOwn(responses, path)) return responses[path](signal, headers, cache);
            return new Response(new Uint8Array({ "game.wasm": 3, "data/manifest": 1, "data/world.aepak": 2 }[path]));
        },
        WebAssembly: { instantiate: async () => ({ instance: {} }) },
        Go: class { async run() { await run(context, this); finish("running"); } },
    });
    vm.runInContext(loader, context);
    return { calls, finished, context };
}

for (const [language, blocked, enabled, failed] of [
    [undefined, "Enable sound", "Mute", "Sound unavailable"],
    ["ru-RU", "Включить звук", "Выключить звук", "Звук недоступен"],
]) {
    test(`audio controls report unlock and device failure in ${language || "default locale"}`, async () => {
        const { context, finished } = launch({ navigator: language && { language } });
        assert.equal(await finished, "running");
        const button = context.document.getElementById("mute");
        const classes = new Set();
        button.classList.toggle = (name, on) => on ? classes.add(name) : classes.delete(name);
        button.setAttribute = (name, value) => { button[name] = value; };
        for (const [state, unavailable, label] of [
            ["suspended", false, blocked], ["running", false, enabled], ["closed", true, failed],
        ]) {
            context.aegoAudioState(state, false, unavailable);
            assert.equal(button.title, label);
            assert.equal(button["aria-label"], label);
            assert.equal(button.disabled, unavailable);
            assert.equal(classes.has("unlock"), state === "suspended");
            assert.equal(classes.has("muted"), state !== "running");
        }
    });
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

test("disarms pending Go timers after a rejected start", async () => {
    const pending = new Map();
    const { finished } = launch({ run(_, go) {
        go._scheduledTimeouts = pending;
        pending.set(1, setTimeout(() => assert.fail("resumed exited game"), 30));
        throw new Error("startup failed");
    } });
    assert.equal(await finished, "startup failed");
    assert.equal(pending.size, 0);
});

const archive = { path: "ab".repeat(32) + ".aepak", size: 12, range: true };
for (const problem of ["short cache hit", "short origin", "oversized", "wrong offset", "cancel"]) {
    test("range cache recovery: " + problem, async () => {
        const requests = [];
        const owner = new AbortController();
        const { finished } = launch({
            listing: { ...index, files: [archive] },
            responses: { ["data/" + archive.path]: (_, headers, cache) => {
                requests.push([headers.Range, cache]);
                const good = problem === "short cache hit" && cache === "reload";
                const bytes = good ? [3, 4] : problem === "oversized" ? [3, 4, 5] : [3];
                if (problem === "cancel") owner.abort();
                return new Response(new Uint8Array(bytes), {
                    status: 206,
                    headers: { "Content-Range": problem === "wrong offset" ? "bytes 4-5/12" : "bytes 3-4/12" },
                });
            }},
            async run(context) {
                const read = context.aegoData.readArchive(3, 2, owner.signal);
                if (problem === "short cache hit") assert.deepEqual([...await read], [3, 4]);
                else if (problem === "cancel") await assert.rejects(read, { name: "AbortError" });
                else await assert.rejects(read, problem === "wrong offset" ? /invalid Content-Range/ : /unexpected download size/);
            },
        });
        assert.equal(await finished, "running");
        const expected = [["bytes=3-4", "default"]];
        if (problem.startsWith("short")) expected.push(["bytes=3-4", "reload"]);
        assert.deepEqual(requests, expected);
    });
}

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

for (const full of [false,true]) {
    test("a cold ranged game retains starting dependencies when offline, full response " + full, async () => {
        const requests = [];
        let online = true;
        const {finished} = launch({
            listing: {...index, files: [{...archive, startup: [[3, 2], [7, 1]]}]},
            responses: { ["data/" + archive.path]: (_, headers) => {
                if (!online) throw new Error("offline");
                requests.push(headers.Range);
                const bytes = Uint8Array.from({length: archive.size}, (_,i)=>i);
                if (full) return new Response(bytes);
                const [,a,b] = /bytes=(\d+)-(\d+)/.exec(headers.Range).map(Number);
                return new Response(bytes.slice(a,b+1), {status:206, headers:{"Content-Range": "bytes "+a+"-"+b+"/"+bytes.length}});
            }},
            async run(context) {
                const read = context.aegoData.readArchive;
                online = false;
                assert.deepEqual(requests,full ? ["bytes=3-4"] : ["bytes=3-4","bytes=7-7"]);
                for (let i=0;i<2;i++) {
                    assert.deepEqual([...await read(3,2)],[3,4]);
                    assert.deepEqual([...await read(7,1)],[7]);
                }
                if (!full) await assert.rejects(read(3,3),/offline/);
                online = true;
                assert.deepEqual([...await read(9,3)],[9,10,11]);
                assert.equal(requests.length,full ? 1 : 3);
            }
        });
        assert.equal(await finished,"running");
    });
}

test("refuses invalid, overlapping and oversized preload lists before any range download", async () => {
    for (const startup of [false, [[1]], [[0,0]], [[-1,2]], [[3,2],[4,1]], [[9,4]], Array(2049).fill([2,1]), [[0,33554433]]]) {
        const size = startup?.[0]?.[1] === 33554433 ? 33554434 : archive.size;
        const {finished,calls} = launch({listing:{...index,files:[{...archive,size,startup}]}});
        assert.match(await finished,/Invalid startup/);
        assert.equal(calls.some(url=>url.endsWith(".aepak")),false);
    }
});

for (const status of [200, 206]) {
    test("closing a movie cancels its HTTP " + status + " body without retrying or poisoning other reads", async () => {
        const calls = [];
        let started;
        const pending = new Promise(resolve => { started = resolve; });
        const { finished, context } = launch({
            listing: { ...index, files: [archive] },
            responses: { ["data/" + archive.path]: (signal, headers) => {
                calls.push(headers.Range);
                const options = { status, headers: { "Content-Range": "bytes 3-4/12" } };
                if (calls.length === 1) {
                    return new Response(new ReadableStream({
                        start(controller) {
                            controller.enqueue(Uint8Array.of(3));
                            signal.addEventListener("abort", () => controller.error(signal.reason), { once: true });
                            started(signal);
                        },
                    }), options);
                }
                const bytes = Uint8Array.from({length: archive.size}, (_, i) => i);
                return new Response(status === 206 ? bytes.slice(3,5) : bytes, options);
            } },
        });
        assert.equal(await finished, "running");
        const read = context.aegoData.readArchive;
        const owner = new AbortController();
        const first = read(3, 2, owner.signal);
        const network = await pending;
        owner.abort();
        await assert.rejects(first, { name: "AbortError" });
        assert.equal(network.aborted, true);
        await assert.rejects(read(3, 2, owner.signal), { name: "AbortError" });
        assert.deepEqual([...await read(3, 2)], [3, 4]);
        assert.deepEqual(calls, ["bytes=3-4", "bytes=3-4"]);
    });
}

test("late AudioWorklet callbacks stay detached once the Go player exits", async () => {
    const results = [];
    let succeed, fail;
    const {context, finished} = launch({async run(g,go) {
        const ok = value => results.push(value);
        const bad = error => results.push(error.message);
        g.aegoOnWorkletLoad(Promise.resolve("ready"),ok,bad);
        g.aegoOnWorkletLoad(Promise.reject(new Error("failed")),ok,bad);
        g.aegoOnWorkletLoad(new Promise(done => {succeed=done;}),ok,bad);
        g.aegoOnWorkletLoad(new Promise((_, reject) => {fail=reject;}),ok,bad);
        await Promise.resolve();
        g.aegoOnWorkletLoad(Promise.reject(new Error("exiting")),ok,bad);
        go.exited = true;
    }});
    assert.equal(await finished,"running");
    await new Promise(resolve => setImmediate(resolve));
    assert.equal(context.aegoOnWorkletLoad, undefined);
    succeed("late");
    fail(new Error("closed"));
    await new Promise(resolve => setImmediate(resolve));
    assert.deepEqual(results, ["ready","failed"]);
});
