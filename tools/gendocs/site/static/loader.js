"use strict";

(function () {
    function meta(name) {
        const m = document.querySelector(`meta[name="${name}"]`);
        return m ? m.content : "";
    }

    const root = meta("aego-root");
    const runtimes = new Map();
    let support = null;

    function script(src) {
        return new Promise((resolve, reject) => {
            const s = document.createElement("script");
            s.src = src;
            s.onload = resolve;
            s.onerror = () => reject(new Error("cannot load " + src));
            document.head.appendChild(s);
        });
    }

    function url(dir, file) {
        const version = meta("aego-" + dir);
        return new URL(root + dir + "/" + file + (version ? "?v=" + version : ""), location.href).href;
    }

    function seen(u, mark) {
        try {
            const key = "aego-seen:" + u.split("?")[0];
            if (mark) localStorage.setItem(key, u);
            return localStorage.getItem(key) === u;
        } catch (_) {
            return false;
        }
    }

    function cached(u) {
        return Promise.resolve(seen(u, false));
    }

    async function count(stream, total, wire, report) {
        const reader = stream.getReader();
        let got = 0;
        let queued = false;
        let finished = false;
        const flush = () => {
            queued = false;
            if (finished) return;
            report({ phase: "download", got, total, wire });
        };
        for (;;) {
            const { done, value } = await reader.read();
            if (done) break;
            got += value.byteLength;
            if (!queued) {
                queued = true;
                requestAnimationFrame(flush);
            }
        }
        finished = true;
        report({ phase: "compile", got, total: total || got });
    }

    async function start(dir, file, readyHook, api, report, onExit) {
        const u = url(dir, file);
        const total = Number(meta("aego-" + dir + "-size")) || 0;
        if (!support) {
            const v = meta("aego-" + dir);
            support = script(root + dir + "/wasm_exec.js" + (v ? "?v=" + v : "")).catch((e) => {
                support = null;
                throw e;
            });
        }
        await support;

        const warm = seen(u, false);
        if (report) report({ phase: warm ? "cache" : "download", got: 0, total });
        let resp = await fetch(u);
        if (!resp.ok) throw new Error(`${file}: HTTP ${resp.status}`);

        if (report && !warm && resp.body) {
            const [compile, progress] = resp.body.tee();
            const wire = (resp.headers.get("Content-Encoding") && Number(meta("aego-" + dir + "-gzip"))) || total;
            count(progress, total, wire, report).catch(() => {});
            resp = new Response(compile, { headers: resp.headers });
        }

        const go = new Go();
        let module;
        if (WebAssembly.instantiateStreaming) {
            try {
                module = await WebAssembly.instantiateStreaming(resp.clone(), go.importObject);
            } catch (streamError) {
                try {
                    module = await WebAssembly.instantiate(await resp.arrayBuffer(), go.importObject);
                } catch (byteError) {
                    throw new AggregateError([streamError, byteError], file + ": " + byteError.message);
                }
            }
        } else {
            module = await WebAssembly.instantiate(await resp.arrayBuffer(), go.importObject);
        }
        if (report) report({ phase: "start", got: total, total });
        let notify;
        let timer;
        const ready = new Promise((resolve, reject) => {
            notify = resolve;
            globalThis[readyHook] = notify;
            timer = setTimeout(() => reject(new Error(file + ": ready timeout")), 30000);
        });
        try {
            let running;
            const exit = Promise.resolve(go.run(module.instance))
                .finally(() => {
                    // Clear only this instance's pending wasm_exec.js wakeups.
                    go._scheduledTimeouts?.forEach(timer => clearTimeout(timer));
                    go._scheduledTimeouts?.clear();
                })
                .then(() => { throw new Error(file + ": runtime exited"); })
                .catch(error => {
                    if (running) onExit(running, error);
                    throw error;
                });
            await Promise.race([ready, exit]);
            const out = globalThis[api];
            if (!out) throw new Error(file + " did not start");
            if (out.error) throw new Error(out.error);
            running = out;
            seen(u, true);
            return out;
        } finally {
            clearTimeout(timer);
            if (globalThis[readyHook] === notify) delete globalThis[readyHook];
        }
    }

    globalThis.aegoRuntime = function (dir, file, readyHook, api, report) {
        const key = dir + "/" + file;
        if (!runtimes.has(key)) {
            const listeners = new Set();
            const p = start(dir, file, readyHook, api, (s) => {
                for (const fn of listeners) fn(s);
            }, (stopped, error) => {
                if (runtimes.get(key) !== p) return;
                runtimes.delete(key);
                if (globalThis[api] === stopped) delete globalThis[api];
                document.dispatchEvent(new CustomEvent("aego-runtime-exit", {
                    detail: {runtime: stopped, message: String(error.message || error)},
                }));
            }).catch((err) => {
                if (runtimes.get(key) === p) runtimes.delete(key);
                throw err;
            });
            p.listeners = listeners;
            runtimes.set(key, p);
        }
        const p = runtimes.get(key);
        if (!report) return p;
        p.listeners.add(report);
        return p.finally(() => p.listeners.delete(report));
    };

    globalThis.aegoRuntimeCached = function (dir, file) {
        return cached(url(dir, file));
    };

    globalThis.aegoMB = (n) => (n / 1048576).toFixed(1) + " MB";
})();
