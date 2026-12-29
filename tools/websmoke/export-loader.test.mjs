import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";
import {createHash, webcrypto} from "node:crypto";

const loader = ["delivery", "loader"].map(name =>
    readFileSync(new URL(`../../app/export/web/${name}.js`, import.meta.url), "utf8")).join("\n");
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
        navigator, document, crypto:webcrypto, performance, AbortController, setTimeout, clearTimeout, TextDecoder, Uint8Array,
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

test("WASM exit shows a bounded local report without game or URL text", async () => {
    const parts = { summary: {}, pre: {}, a: {} };
    const { calls, finished, context } = launch({run(ctx, go) {
        const get = id => ctx.document.getElementById(id);
        get("diagnostics").querySelector = name => parts[name];
        get("game").dataset = { aegoRenderer: "canvas2d" };
        ctx.aegoFault("worker");
        ctx.aegoFault("hidden-secret");
        go.exit(2);
    }});
    assert.match(await finished, /execution failed/);
    assert.equal(context.document.getElementById("diagnostics").hidden, false);
    const payload = JSON.parse(parts.pre.textContent);
    assert.equal(payload.cause, "worker");
    assert.equal(payload.renderer, "canvas2d");
    assert.equal(payload.nativeDump, false);
    assert.equal(payload.replay, false);
    assert.equal(decodeURIComponent(parts.a.href.split(",")[1]), parts.pre.textContent);
    assert.doesNotMatch(parts.pre.textContent, /hidden-secret/);
    assert.ok(calls.every(x => x.startsWith("data/") || x.startsWith("game.wasm")));
});

test("a failure after startup reattaches the report before writing WebGL2 details", async () => {
    const parts = {summary:{}, p:{}, pre:{}, a:{}};
    const {finished} = launch({run(ctx) {
        const doc = ctx.document;
        const lookup = doc.getElementById.bind(doc);
        const panel = lookup("loader");
        lookup("game").dataset = {aegoRenderer:"webgl2"};
        lookup("diagnostics").querySelector = name => parts[name];
        panel.isConnected = false;
        doc.body = {appendChild(node) { assert.equal(node, panel); panel.isConnected = true; }};
        doc.getElementById = id => id === "diagnostics" && !panel.isConnected ? null : lookup(id);
        ctx.aegoFail("worker stopped");
    }});
    assert.equal(await finished, "worker stopped");
    assert.equal(JSON.parse(parts.pre.textContent).renderer, "webgl2");
    assert.match(parts.p.textContent, /JS\/WASM/);
});

test("startup diagnostics do not include loader error messages", async () => {
    const parts = { summary: {}, pre: {}, a: {} };
    const { finished } = launch({run(ctx) {
        const get = id => ctx.document.getElementById(id);
        get("diagnostics").querySelector = name => parts[name];
        get("game").dataset = {};
        ctx.aegoFail("private/path?token=" + "X".repeat(10000));
    }});
    assert.equal((await finished).length, 4096);
    assert.equal(JSON.parse(parts.pre.textContent).stage, "startup");
    assert.doesNotMatch(parts.pre.textContent, /private|token|XXXXX/);
});

const generation = "c".repeat(64);
const second = { ...archive, path: "cd".repeat(32) + ".aepak" };
function partial(value, etag, headers = {}) {
    return new Response(new Uint8Array([value, value]), { status: 206,
        headers: { "Content-Range": "bytes 3-4/12", ETag: etag, ...headers } });
}

test("independent range readers use the generation and package identity", async () => {
    const { finished, context } = launch({
        listing: { ...index, generation, files: [{...archive, startup:[[3,2]]}, second] },
        responses: { ["data/"+archive.path]: () => partial(11, "one"), ["data/"+second.path]: () => partial(42, "two") },
    });
    assert.equal(await finished, "running");
    const [first, other] = context.aegoData.archives;
    assert.equal(first.generation, generation);
    assert.equal(other.path, second.path);
    assert.deepEqual([...await first.read(3,2)], [11,11]);
    assert.deepEqual([...await other.read(3,2)], [42,42]);
});

test("aggregate startup bytes and number of ranges are checked before any transfer", async () => {
    for (const startup of [[[0, 17<<20]], Array.from({ length: 1025 }, (_,i) => [i,1])]) {
        const files = [archive,second].map(a => ({ ...a, size: 32<<20, startup }));
        const { calls, finished } = launch({listing:{...index, generation, files}});
        assert.match(await finished,/Invalid startup plan across packages/);
        assert.equal(calls.length, 1);
    }
});

test("canceling one consumer does not abort another owner's read", async () => {
    let requests = 0, release;
    const { finished, context } = launch({
        listing: { ...index, files: [archive] },
        responses: { ["data/"+archive.path]: signal => new Promise(resolve => {
            requests++;
            release = () => {
                assert.equal(signal.aborted,false);
                resolve(partial(5,"same"));
            };
        }) },
    });
    assert.equal(await finished, "running");
    const a = new AbortController();
    const read = context.aegoData.readArchive;
    const first = read(3,2,a.signal);
    const other = read(3,2);
    a.abort();
    await assert.rejects(first,{name:"AbortError"});
    release();
    assert.deepEqual([...await other],[5,5]);
    assert.equal(requests,1);
});

for (const status of [304, 429, 503, 404, 416]) {
    test("archive HTTP "+status+" has a bounded recovery policy", async () => {
        const caches = [];
        const { finished, context } = launch({
            listing: { ...index, files: [archive] },
            responses: { ["data/"+archive.path]: (_,headers,cache) => {
                caches.push(cache);
                return caches.length>1 ? partial(7,"same") : new Response(null,{status,headers:{"Retry-After":"0"}});
            } },
        });
        assert.equal(await finished, "running");
        const read = context.aegoData.readArchive;
        if (status===404||status===416) {
            await assert.rejects(read(3,2),new RegExp(String(status)));
            if(status===416)await assert.rejects(read(3,2),/reload/);
            assert.deepEqual(caches,["default"]);
        } else {
            assert.deepEqual([...await read(3,2)], [7,7]);
            assert.deepEqual(caches,["default","reload"]);
        }
    });
}

test("an ETag change invalidates even cached startup bytes", async () => {
    let calls = 0;
    const { finished, context } = launch({
        listing: { ...index, files: [{...archive, startup:[[3,2]]}] },
        responses: { ["data/"+archive.path]: () => partial(1,String(++calls)) },
    });
    assert.equal(await finished,"running");
    const read = context.aegoData.readArchive;
    await assert.rejects(read(5,2),/archive changed/);
    await assert.rejects(read(3,2),/reload/);
    assert.equal(calls,2);
});

test("large 200 fallback and transformed or mis-sized responses are rejected", async () => {
    for (const [response, error] of [
        [new Response(null), /cache budget/],
        [partial(3,"tag",{"Content-Encoding":"br"}), /encoding/],
        [partial(3,"tag",{"Content-Length":"12"}), /Content-Length/],
    ]) {
        const { finished, context } = launch({
            listing: { ...index, files: [{...archive, size:response.status===200 ? 256<<20 : 12}] },
            responses: { ["data/"+archive.path]:()=>response },
        });
        assert.equal(await finished,"running");
        await assert.rejects(context.aegoData.readArchive(3,2), error);
    }
});

test("the archive digest covers bytes outside the requested range before a full response is cached", async () => {
    const bytes = new Uint8Array(archive.size);
    const sha256 = createHash("sha256").update(bytes).digest("hex");
    const {finished, context, calls} = launch({
        listing: {...index, generation, files: [{...archive,sha256},{...second,sha256}]},
        responses: {
            ["data/"+archive.path]: () => new Response(bytes.with(0,1)),
            ["data/"+second.path]: () => new Response(bytes),
        },
    });
    assert.equal(await finished,"running");
    const [bad,good] = context.aegoData.archives;
    await assert.rejects(bad.read(3,2),/checksum mismatch/);
    await assert.rejects(bad.read(3,2),/reload the catalog/);
    assert.deepEqual([...await good.read(3,2)],[0,0]);
    assert.deepEqual([...await good.read(7,2)],[0,0]);
    assert.equal(calls.filter(url=>url.endsWith(".aepak")).length,2);
});

test("a manifest from a different release cannot launch a game even at the expected size", async () => {
    const {finished,context} = launch({listing:{...index,manifest:{...index.manifest,sha256:"0".repeat(64)}}});
    assert.match(await finished,/checksum mismatch/);
    assert.equal(context.aegoData,undefined);
});

test("parallel invalid ranges invalidate the reader together and refresh the catalog once", async () => {
    const {finished,context,calls} = launch({
        listing:{...index,files:[archive]},
        responses:{["data/"+archive.path]:()=>new Response(null,{status:416})},
    });
    assert.equal(await finished,"running");
    const read = context.aegoData.readArchive;
    await Promise.all([3,7].map(at=>assert.rejects(read(at,2),/416.*check archive size/)));
    await assert.rejects(read(3,2),/reload the catalog/);
    assert.equal(calls.filter(url=>url.startsWith("data/files.json")).length,2);
    assert.equal(calls.filter(url=>url.endsWith(".aepak")).length,2);
});
