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
    globalThis.aegoSaveUnavailable = () => {
        const notice = document.getElementById("save-recovery");
        const close = notice.querySelector("button");
        close.textContent = ru ? "Закрыть" : "Close";
        close.onclick = () => {
            notice.hidden = true;
            canvas.focus();
        };
        notice.hidden = false;
        notice.querySelector("span").textContent = ru
            ? "Для этого сохранения нужна другая глава или версия игры. Установите её и повторите попытку. Сохранение не изменилось."
            : "This save needs a different chapter or game version. Install it and try again. Your save is unchanged.";
    };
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

    let playing = false;
    let failureKind = "";
    const codes = new Set(["AES6001", "AES6002", "AES6003", "AES6004", "AES6005", "AES6006", "AES6007", "AES6008", "AES6009", "AES6010"]);
    globalThis.aegoFault = (kind) => {
        if (codes.has(kind) || ["worker", "panic"].includes(kind)) failureKind = kind;
    };

    function diagnostics() {
        const box = document.getElementById("diagnostics");
        if (!box?.querySelector) return;
        const summary = {
            version: 1, target: "web", build: /^[0-9a-f]{12}$/.test(build) ? build : "unknown",
            stage: playing ? "play" : "startup",
            cause: failureKind || "host",
            wasm: typeof WebAssembly === "object",
            renderer: canvas.dataset.aegoRenderer === "canvas2d" ? "canvas2d" : "unknown",
            nativeDump: false, replay: false,
        };
        const json = JSON.stringify(summary, null, 2);
        box.querySelector("summary").textContent = ru ? "Локальный отчёт о сбое" : "Local failure report";
        box.querySelector("pre").textContent = json;
        const link = box.querySelector("a");
        link.textContent = ru ? "Скачать JSON без стека и данных игры" : "Download JSON without stack or game data";
        link.href = "data:application/json;charset=utf-8," + encodeURIComponent(json);
        box.hidden = false;
    }

    function fail(msg) {
        loader.classList.remove("done");
        loader.classList.add("failed");
        status.textContent = playing ? (ru ? "Игра остановлена" : "The game stopped")
            : (ru ? "Не удалось запустить игру" : "The game cannot start");
        errorBox.textContent = String(msg).slice(0, 4096);
        errorBox.hidden = false;
        diagnostics();
        if (!loader.isConnected) document.body.appendChild(loader);
    }

    globalThis.aegoFail = fail;
    globalThis.aegoStarted = function () {
        playing = true;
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
    class TransientFetch extends Error {
        constructor(message, delay = 100) { super(message); this.delay = delay; }
    }
    const fullBudget = 64 * 1024 * 1024;
    let fullBytes = 0;

    function pause(ms, signal) {
        return new Promise((resolve, reject) => {
            const finish = () => {
                clearTimeout(timer);
                signal?.removeEventListener("abort", finish);
                downloads.signal.removeEventListener("abort", finish);
                const error = signal?.aborted ? signal.reason : downloads.signal.reason;
                if (error) reject(error);
                else resolve();
            };
            const timer = setTimeout(finish, ms);
            signal?.addEventListener("abort", finish, { once: true });
            downloads.signal.addEventListener("abort", finish, { once: true });
            if (signal?.aborted || downloads.signal.aborted) finish();
        });
    }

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
        let counted = 0, reserved = 0;
        try {
            const headers = range ? { Range: `bytes=${range.at}-${range.at + range.length - 1}` } : {};
            const resp = await fetch(url, { signal: ctl.signal, cache, headers, redirect: "error" });
            if (resp.redirected) throw new Error("Unexpected redirect for " + url);
            if (resp.status === 304 && cache === "default") throw new TransientFetch(url + ": missing cached response", 0);
            if (resp.status === 429 || (resp.status >= 500 && resp.status < 600)) {
                const raw = resp.headers.get("Retry-After");
                const delay = raw == null ? 100 : /^\d+$/.test(raw) ? Number(raw) * 1000 : Date.parse(raw) - Date.now();
                if (Number.isFinite(delay) && delay <= 5000) throw new TransientFetch(url + ": HTTP " + resp.status, Math.max(0, delay));
            }
            if (range && resp.status === 416) {
                range.identity.invalid = true;
                throw new Error(url + ": range no longer available (416), reload the catalog");
            }
            if (!resp.ok) throw new Error(`${url}: HTTP ${resp.status}`);
            kick();
            if (range) {
                const encoding = resp.headers.get("Content-Encoding");
                if (encoding && encoding.toLowerCase() !== "identity") throw new Error(url + ": unexpected archive encoding");
                const identity = range.identity;
                const tag = resp.headers.get("ETag");
                if (identity.invalid || (identity.etag !== undefined && identity.etag !== tag)) {
                    identity.invalid = true;
                    throw new Error(url + ": archive changed, reload the catalog");
                }
                identity.etag = tag;
                if (resp.status === 200) {
                    if (expected > fullBudget - fullBytes) throw new Error(url + ": full response exceeds archive cache budget");
                    reserved = expected;
                    fullBytes += reserved;
                }
            }
            if (range && resp.status === 206) {
                const want = `bytes ${range.at}-${range.at + range.length - 1}/${expected}`;
                if (resp.headers.get("Content-Range") !== want) throw new Error(`${url}: invalid Content-Range`);
                expected = range.length;
            } else if (range && resp.status !== 200) {
                throw new Error(`${url}: unexpected archive response ${resp.status}`);
            }
            const declared = resp.headers.get("Content-Length");
            if (range && declared !== null && (!/^\d+$/.test(declared) || Number(declared) !== expected)) {
                throw new Error(url + ": invalid Content-Length");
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
            fullBytes -= reserved;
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
                const transient = e instanceof TransientFetch || e?.name === "TypeError";
                const retry = transient || e?.name === "AbortError" || (i === 0 && e instanceof ShortRangeError);
                if (downloads.signal.aborted || !retry || i + 1 >= TRIES) throw e;
                if (transient) await pause(e.delay ?? 100 * (i + 1), range?.signal);
            }
        }
    }

    function sharedRead(pending, key, signal, fetchBytes) {
        let request = pending.get(key);
        if (!request) {
            const controller = new AbortController();
            request = { controller, owners: 0, promise: fetchBytes(controller.signal) };
            pending.set(key, request);
        }
        request.owners++;
        return new Promise((resolve, reject) => {
            let closed = false;
            const finish = (done, value) => {
                if (closed) return;
                closed = true;
                signal?.removeEventListener("abort", abort);
                if (--request.owners === 0) {
                    pending.delete(key);
                    if (signal?.aborted) request.controller.abort();
                }
                done(value);
            };
            const abort = () => finish(reject, signal.reason);
            request.promise.then(bytes => finish(resolve, bytes), error => finish(reject, error));
            signal?.addEventListener("abort", abort, { once: true });
            if (signal?.aborted) abort();
        });
    }

    function archiveReader(file, generation) {
        let full;
        const ready = new Map(), pending = new Map();
        const identity = { generation, path: file.path };
        async function get(at, length, signal) {
            if (signal?.aborted) throw signal.reason;
            if (!Number.isSafeInteger(at) || !Number.isSafeInteger(length) || at < 0 ||
                length <= 0 || at + length > file.size) throw new Error("Invalid archive range");
            if (identity.invalid) throw new Error("Archive changed, reload the catalog");
            const hit = ready.get(at);
            if (hit?.length === length) return hit;
            if (!full) {
                return sharedRead(pending, at + ":" + length, signal, async owner => {
                    const bytes = await read("data/" + identity.path, file.size, { at, length, signal: owner, identity });
                    if (bytes.length === file.size) {
                        if (full || identity.invalid || owner.aborted) fullBytes -= bytes.length;
                        else { full = bytes; ready.clear(); }
                    }
                    if (owner.aborted) throw owner.reason;
                    if (identity.invalid) throw new Error("Archive changed, reload the catalog");
                    return bytes.length === file.size ? full.subarray(at, at + length) : bytes;
                });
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
        const retain = async ([at, length]) => {
            const bytes = await get(at, length);
            if (!full) ready.set(at, bytes);
            progress(length);
        };
        return { path: file.path, generation, size: file.size, read: get, bytes: size, count: startup.length,
            async preload() {
                if (!startup.length) return;
                await retain(startup[0]);
                if (!full) await each(startup.slice(1), retain);
                else progress(size - startup[0][1]);
            }
        };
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
        const generation = list.generation;
        if (remote.length > 64 || (remote.length > 1 && !generation) ||
            (generation !== undefined && (!remote.length || typeof generation !== "string" || !/^[a-f0-9]{64}$/.test(generation))) ||
            remote.some(f => !/^[a-f0-9]{64}\.aepak$/.test(f.path) || !f.size || f.size > 2 ** 32)) {
            throw new Error("Invalid ranged game archive");
        }
        const initialFiles = list.files.filter(f => f.range !== true);
        const archives = remote.map(f => archiveReader(f, generation));
        let bytesPlanned = 0, requests = 0;
        for (const a of archives) {
            if ((bytesPlanned += a.bytes) > indexLimit || (requests += a.count) > 2048) throw new Error("Invalid startup plan across packages");
            data += a.bytes - a.size;
        }
        async function preload() {
            for (const a of archives) await a.preload();
        }
        total = list.wasm + data;
        if (!Number.isSafeInteger(total) || total > 2 ** 32) throw new Error("Game download exceeds WASM memory");
        wire = (list.wasmGzip || list.wasm) + data;
        const [bytes, manifest, audio] = await Promise.all([
            read(`game.wasm?v=${build}`, list.wasm),
            read(`data/${list.manifest.path}?v=${build}`, list.manifest.size),
            typeof globalThis.AegoPrepareAudioWorker === "function"
                ? globalThis.AegoPrepareAudioWorker(`audio-mixer.wasm?v=${build}`, `audio-worker.js?v=${build}`)
                : null,
            preload(),
            each(initialFiles, async (f) => { files[f.path] = await read(`data/${f.path}`, f.size); }),
        ]);
        globalThis.aegoData = generation
            ? { manifest, files, generation, archives }
            : { manifest, files, archive: remote[0], readArchive: archives[0]?.read };
        globalThis.aegoAudioWorkerConfig = audio;
        status.textContent = "Starting…";
        bar.style.width = "";
        bar.classList.add("indeterminate");
        const go = new Go();
        const exit = go.exit;
        go.exit = (code) => {
            if (code && errorBox.hidden) fail(ru ? "Ошибка выполнения WebAssembly" : "WebAssembly execution failed");
            exit?.call(go, code);
        };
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
