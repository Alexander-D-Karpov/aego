"use strict";

(function () {
    const build = document.documentElement.dataset.build || "";
    if (document.documentElement.dataset.sound === "off") globalThis.aegoSoundDefault = false;
    const canvas = document.getElementById("game");
    const loader = document.getElementById("loader");
    const bar = document.getElementById("bar");
    const status = document.getElementById("status");
    const errorBox = document.getElementById("error");
    const full = document.getElementById("fullscreen");
    const mute = document.getElementById("mute");

    const ru = globalThis.navigator?.language?.toLowerCase().startsWith("ru") ?? false;
    let unlockPress = false;
    globalThis.aegoAudioState = (state, muted, failed) => {
        const blocked = !muted && state !== "running" && !failed;
        mute.disabled = failed;
        mute.classList.toggle("unlock", blocked);
        mute.classList.toggle("muted", blocked || muted || failed);
        mute.title = failed ? (ru ? "Звук недоступен" : "Sound unavailable")
            : blocked ? (ru ? "Включить звук" : "Enable sound")
            : muted ? (ru ? "Включить звук" : "Unmute")
            : (ru ? "Выключить звук" : "Mute");
        mute.setAttribute("aria-label", mute.title);
    };
    const PARALLEL = 6;
    const started = performance.now();
    let total = 0;
    let wire = 0;
    let got = 0;

    function mb(n) {
        return (n / 1048576).toFixed(1) + " MB";
    }

    function fail(msg) {
        loader.classList.remove("done");
        loader.classList.add("failed");
        status.textContent = "The game cannot start";
        errorBox.textContent = String(msg);
        errorBox.hidden = false;
        if (!loader.isConnected) document.body.appendChild(loader);
    }

    globalThis.aegoFail = fail;
    globalThis.aegoStarted = function () {
        window.aegoBoot = Math.round(performance.now() - started);
        if (canvas.dataset.aegoRenderer === "canvas2d") {
            const note = document.createElement("div");
            note.setAttribute("role", "status");
            note.style.cssText = "position:fixed;left:8px;top:8px;max-width:65%;padding:4px 8px;border-radius:4px;color:white;background:#101722da;pointer-events:none;font-size:12px";
            note.textContent = ru
                ? "Canvas 2D · Упрощённая графика без WebGL 2"
                : "Canvas 2D · Simplified graphics without WebGL 2";
            document.body.appendChild(note);
            setTimeout(() => note.remove(), 4500);
        }
        loader.classList.add("done");
        setTimeout(() => {
            if (errorBox.hidden) loader.remove();
        }, 300);
        full.hidden = !fullscreenOf(document.documentElement);
        mute.hidden = typeof globalThis.aegoAudioMute !== "function";
        canvas.focus();
    };

    // The whole page goes fullscreen, so the touch gamepad and the buttons stay over the canvas.
    function fullscreenOf(el) {
        return el.requestFullscreen || el.webkitRequestFullscreen;
    }
    full.addEventListener("click", () => {
        const el = document.documentElement;
        const done = fullscreenOf(el).call(el);
        if (done && done.catch) done.catch(() => {});
        canvas.focus();
    });
    // The game's pointerdown or keydown listener may unlock audio before the button receives click.
    function rememberUnlock() { unlockPress = mute.classList.contains("unlock"); }
    mute.addEventListener("pointerdown", rememberUnlock);
    mute.addEventListener("keydown", event => {
        if (!event.repeat && (event.key === " " || event.key === "Enter")) rememberUnlock();
    });
    mute.addEventListener("pointercancel", () => { unlockPress = false; });
    mute.addEventListener("click", () => {
        if (unlockPress || mute.classList.contains("unlock")) globalThis.aegoAudioUnlock();
        else globalThis.aegoAudioMute(!globalThis.aegoAudioMute());
        unlockPress = false;
        canvas.focus();
    });
    const onFullscreen = () => {
        full.hidden = !!(document.fullscreenElement || document.webkitFullscreenElement);
    };
    document.addEventListener("fullscreenchange", onFullscreen);
    document.addEventListener("webkitfullscreenchange", onFullscreen);

    function progress(n) {
        got += n;
        if (!total) return;
        bar.style.width = Math.min(100, (got * 100) / total) + "%";
        status.textContent = `${mb((got * wire) / total)} of ${mb(wire)}`;
    }

    // A request that delivers nothing for STALL ms is aborted and made again past the HTTP cache; a stuck cache entry must not leave the page on "Loading…".
    const STALL = 8000;
    const TRIES = 3;

    const downloads = new AbortController();
    const indexLimit = 32 * 1024 * 1024;

    // A sparse HTTP cache can return a valid Content-Range but only the first fragment of its body.
    class ShortRangeError extends Error {}

    async function readOnce(url, cache, expected, range) {
        const ctl = new AbortController();
        const abort = () => ctl.abort();
        if (downloads.signal.aborted) throw downloads.signal.reason;
        const signal = range?.signal;
        if (signal?.aborted) throw signal.reason;
        downloads.signal.addEventListener("abort", abort, { once: true });
        signal?.addEventListener("abort", abort, { once: true });
        let timer = setTimeout(() => ctl.abort(), STALL);
        const kick = () => {
            clearTimeout(timer);
            timer = setTimeout(() => ctl.abort(), STALL);
        };
        let counted = 0;
        try {
            const headers = range ? { Range: `bytes=${range.at}-${range.at + range.length - 1}` } : {};
            const resp = await fetch(url, { signal: ctl.signal, cache, headers });
            if (!resp.ok) throw new Error(`${url}: HTTP ${resp.status}`);
            kick();
            if (range && resp.status === 206) {
                const want = `bytes ${range.at}-${range.at + range.length - 1}/${expected}`;
                if (resp.headers.get("Content-Range") !== want) throw new Error(`${url}: invalid Content-Range`);
                expected = range.length;
            } else if (range && resp.status !== 200) {
                throw new Error(`${url}: unexpected archive response ${resp.status}`);
            }
            const limit = expected ?? indexLimit;
            const check = (size, complete) => {
                if (size > limit || (complete && expected !== undefined && size !== expected)) {
                    const Failure = range && resp.status === 206 && size < limit ? ShortRangeError : Error;
                    throw new Failure(`${url}: unexpected download size ${size} (expected ${expected ?? "at most " + limit})`);
                }
            };
            if (!resp.body) {
                const all = new Uint8Array(await resp.arrayBuffer());
                check(all.byteLength, true);
                if (!range) progress(all.byteLength);
                return all;
            }
            const out = expected === undefined ? null : new Uint8Array(expected);
            const parts = [];
            const reader = resp.body.getReader();
            for (;;) {
                const { done, value } = await reader.read();
                if (done) break;
                kick();
                check(counted + value.byteLength, false);
                if (out) out.set(value, counted);
                else parts.push(value);
                counted += value.byteLength;
                if (!range) progress(value.byteLength);
            }
            check(counted, true);
            if (out) return out;
            const joined = new Uint8Array(counted);
            let at = 0;
            for (const part of parts) {
                joined.set(part, at);
                at += part.byteLength;
            }
            return joined;
        } catch (e) {
            ctl.abort();
            if (!range) got -= counted;
            throw e;
        } finally {
            signal?.removeEventListener("abort", abort);
            downloads.signal.removeEventListener("abort", abort);
            clearTimeout(timer);
        }
    }

    async function read(url, expected, range) {
        for (let i = 0; ; i++) {
            try {
                return await readOnce(url, i === 0 ? "default" : "reload", expected, range);
            } catch (e) {
                if (range?.signal?.aborted) throw range.signal.reason;
                const retry = e?.name === "AbortError" || (i === 0 && e instanceof ShortRangeError);
                if (downloads.signal.aborted || !retry || i + 1 >= TRIES) throw e;
            }
        }
    }

    async function archiveReader(file) {
        let full;
        const ready = new Map();
        async function get(at, length, signal) {
            if (signal?.aborted) throw signal.reason;
            if (!Number.isSafeInteger(at) || !Number.isSafeInteger(length) || at < 0 ||
                length <= 0 || at + length > file.size) throw new Error("Invalid archive range");
            const hit = ready.get(at);
            if (hit?.length === length) return hit;
            if (!full) {
                const bytes = await read(`data/${file.path}`, file.size, { at, length, signal });
                if (signal?.aborted) throw signal.reason;
                if (bytes.length !== file.size) return bytes;
                full = bytes;
                ready.clear();
            }
            return full.subarray(at, at + length);
        }
        const startup = file.startup ?? [];
        let size = 0, end = 0;
        if (!Array.isArray(startup) || startup.length > 2048) throw new Error("Invalid startup plan");
        for (const item of startup) {
            if (!Array.isArray(item) || item.length !== 2) throw new Error("Invalid startup range");
            const [at, length] = item;
            if (!Number.isSafeInteger(at) || !Number.isSafeInteger(length) || at < end || length <= 0 ||
                at > file.size - length || (size += length) > 32 * 1024 * 1024) throw new Error("Invalid startup range");
            end = at + length;
        }
        total += size;
        wire += size;
        const retain = async ([at, length]) => {
            const bytes = await get(at, length);
            if (!full) ready.set(at, bytes);
            progress(length);
        };
        if (startup.length) {
            await retain(startup[0]);
            if (!full) await each(startup.slice(1), retain);
            else progress(size - startup[0][1]);
        }
        return get;
    }

    async function readJSON(url) {
        return JSON.parse(new TextDecoder().decode(await read(url)));
    }

    async function each(items, fn) {
        let next = 0;
        const worker = async () => {
            while (next < items.length) await fn(items[next++]);
        };
        await Promise.all(Array.from({ length: Math.min(PARALLEL, items.length) }, worker));
    }

    async function start() {
        // Compile alongside the game download; a failure remains a startup-only local-audio fallback and cannot replay an attached Worker.
        const list = await readJSON(`data/files.json?v=${build}`);
        const files = Object.create(null);
        const paths = new Set();
        if (!Number.isSafeInteger(list.wasm) || list.wasm <= 0 || !Array.isArray(list.files)) {
            throw new Error("Invalid web export index");
        }
        got = 0;
        let data = 0;
        for (const entry of [list.manifest, ...list.files]) {
            if (!entry || typeof entry.path !== "string" || paths.has(entry.path) ||
                entry.path.split("/").some(part => !part || part === "." || part === "..") ||
                /[\\?#%]/.test(entry.path) || !Number.isSafeInteger(entry.size) || entry.size < 0) {
                throw new Error("Invalid web export file");
            }
            paths.add(entry.path);
            data += entry.size;
        }
        const remote = list.files.filter(f => f.range === true);
        if (remote.length > 1 || remote.some(f => !/^[a-f0-9]{64}\.aepak$/.test(f.path))) {
            throw new Error("Invalid ranged game archive");
        }
        const initialFiles = list.files.filter(f => f.range !== true);
        if (remote.length) data -= remote[0].size;
        total = list.wasm + data;
        if (!Number.isSafeInteger(total) || total > 2 ** 32) throw new Error("Game download exceeds WASM memory");
        wire = (list.wasmGzip || list.wasm) + data;
        const [bytes, manifest, audio, readArchive] = await Promise.all([
            read(`game.wasm?v=${build}`, list.wasm),
            read(`data/${list.manifest.path}?v=${build}`, list.manifest.size),
            typeof globalThis.AegoPrepareAudioWorker === "function"
                ? globalThis.AegoPrepareAudioWorker(`audio-mixer.wasm?v=${build}`, `audio-worker.js?v=${build}`)
                : null,
            remote.length ? archiveReader(remote[0]) : undefined,
            each(initialFiles, async (f) => { files[f.path] = await read(`data/${f.path}`, f.size); }),
        ]);
        globalThis.aegoData = { manifest, files, archive: remote[0], readArchive };
        globalThis.aegoAudioWorkerConfig = audio;
        status.textContent = "Starting…";
        bar.style.width = "";
        bar.classList.add("indeterminate");
        const go = new Go();
        const { instance } = await WebAssembly.instantiate(bytes, go.importObject);
        // addModule can settle after the entire WASM program exits.
        let alive = true;
        globalThis.aegoOnWorkletLoad = (pending, loaded, failed) => {
            pending.then(value => { if (alive && !go.exited) loaded(value); },
                         error => { if (alive && !go.exited) failed(error); });
        };
        try {
            await go.run(instance);
        } finally {
            alive = false;
            delete globalThis.aegoOnWorkletLoad;
            // wasm_exec.js may leave a wakeup queued after Go exits.
            go._scheduledTimeouts?.forEach(timer => clearTimeout(timer));
            go._scheduledTimeouts?.clear();
        }
        if (errorBox.hidden && !loader.classList.contains("done")) fail("the game exited during start-up");
    }

    if (typeof WebAssembly !== "object") fail("this browser has no WebAssembly");
    else start().catch((e) => {
        downloads.abort();
        globalThis.aegoData = undefined;
        fail(e && e.message ? e.message : e);
    });
})();
