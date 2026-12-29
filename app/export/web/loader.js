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
    const controller = globalThis.navigator?.serviceWorker?.controller;
    const trial = controller && new URL(controller.scriptURL);
    const main = trial && trial.pathname.endsWith("/offline/offline.js") &&
        [new URL(".",trial).href,new URL("index.html",trial).href].includes(location.href);
    let startedFrames = false;
    async function offerPrevious() {
        if (!main || startedFrames || !trial.searchParams.has("previous")) return;
        const key = "aego-game:"+new URL(".",trial).href+"#"+trial.searchParams.get("previous");
        if (await caches.has(key)) {
            const link = document.getElementById("previous");
            link.textContent = ru ? "Запустить предыдущую версию" : "Play previous version";
            link.hidden = false;
        }
    }
    if (main) setTimeout(()=>offerPrevious().catch(()=>{}),12000);
    function confirmTrial() {
        if (!errorBox.hidden || !globalThis.aegoGame) return;
        if (globalThis.aegoGame.frames()<1) return requestAnimationFrame(confirmTrial);
        startedFrames = true;
        controller.postMessage({started:build});
    }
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
            renderer: ["canvas2d", "webgl2"].includes(canvas.dataset.aegoRenderer) ? canvas.dataset.aegoRenderer : "unknown",
            nativeDump: false, replay: false,
        };
        const json = JSON.stringify(summary, null, 2);
        box.querySelector("summary").textContent = ru ? "Локальный отчёт о сбое" : "Local failure report";
        const detail = box.querySelector("p");
        if (detail) detail.textContent = ru
            ? "В JSON сохранены этап запуска, код ошибки, режим отрисовки и доступность WebAssembly в браузере. Дамп памяти и стек JS/WASM в файл не входят."
            : "The JSON records the loading or play stage, failure code, renderer and WebAssembly availability. It excludes memory dumps and JS/WASM stacks.";
        box.querySelector("pre").textContent = json;
        const link = box.querySelector("a");
        link.textContent = ru ? "Скачать JSON без стека и данных игры" : "Download JSON without stack or game data";
        link.href = "data:application/json;charset=utf-8," + encodeURIComponent(json);
        box.hidden = false;
    }

    function fail(msg) {
        // Reattach the loader before looking up its report and rollback controls.
        if (!loader.isConnected) document.body.appendChild(loader);
        loader.classList.remove("done");
        loader.classList.add("failed");
        status.textContent = playing ? (ru ? "Игра остановлена" : "The game stopped")
            : (ru ? "Не удалось запустить игру" : "The game cannot start");
        errorBox.textContent = String(msg).slice(0, 4096);
        errorBox.hidden = false;
        diagnostics();
        offerPrevious().catch(()=>{});
    }

    globalThis.aegoFail = fail;
    globalThis.aegoStarted = function () {
        playing = true;
        if (main) requestAnimationFrame(confirmTrial);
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

    const delivery = aegoDelivery(build, progress, {ru});
    const {catalog, archiveReader, read, each, indexLimit} = delivery;

    async function start() {
        // Compile alongside the game download; a failure remains a startup-only local-audio fallback and cannot replay an attached Worker.
        const list = await catalog();
        const files = Object.create(null);
        const paths = new Set();
        if (!Number.isSafeInteger(list.wasm) || list.wasm <= 0 || !Array.isArray(list.files)) {
            throw new Error("Invalid web export index");
        }
        got = 0;
        let data = 0;
        for (const entry of [list.manifest, ...list.files]) {
            if (!entry || (entry.sha256 !== undefined && !/^[a-f0-9]{64}$/.test(entry.sha256)) || typeof entry.path !== "string" || paths.has(entry.path) ||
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
            read(`data/${list.manifest.path}?v=${build}`, list.manifest.size, undefined, list.manifest.sha256),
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
        delivery.cancel();
        globalThis.aegoData = undefined;
        fail(e && e.message ? e.message : e);
    });
})();
