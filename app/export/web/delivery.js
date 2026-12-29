"use strict";

// Each player owns a download budget and one immutable catalog.
function aegoDelivery(build, progress, {ru=false, stall=8000, base=""}={}) {
    const PARALLEL = 6;
    // Abort stalled transfers and retry past the HTTP cache.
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

    async function verify(bytes, hash, path) {
        if (!hash || !globalThis.crypto?.subtle) return;
        const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
        const actual = Array.from(digest, b => b.toString(16).padStart(2, "0")).join("");
        if (actual !== hash) throw new Error(path + ": checksum mismatch");
    }

    async function readOnce(url, cache, expected, range) {
        const ctl = new AbortController();
        const abort = () => ctl.abort();
        if (downloads.signal.aborted) throw downloads.signal.reason;
        const signal = range?.signal;
        if (signal?.aborted) throw signal.reason;
        downloads.signal.addEventListener("abort", abort, { once: true });
        signal?.addEventListener("abort", abort, { once: true });
        let timer = setTimeout(() => ctl.abort(), stall);
        const kick = () => {
            clearTimeout(timer);
            timer = setTimeout(() => ctl.abort(), stall);
        };
        let counted = 0, reserved = 0;
        try {
            const headers = range ? { Range: `bytes=${range.at}-${range.at + range.length - 1}` } : {};
            if (range?.identity.etag?.startsWith('"')) headers["If-Range"] = range.identity.etag;
            const resp = await fetch(base + url, { signal: ctl.signal, cache: base ? "no-store" : cache, headers, redirect: "error" });
            if (resp.redirected) throw new Error("Unexpected redirect for " + url);
            if (resp.status === 304 && cache === "default") throw new TransientFetch(url + ": missing cached response", 0);
            if (resp.status === 429 || (resp.status >= 500 && resp.status < 600)) {
                const raw = resp.headers.get("Retry-After");
                const delay = raw == null ? 100 : /^\d+$/.test(raw) ? Number(raw) * 1000 : Date.parse(raw) - Date.now();
                if (Number.isFinite(delay) && delay <= 5000) throw new TransientFetch(url + ": HTTP " + resp.status, Math.max(0, delay));
            }
            if (range && resp.status === 416) {
                ctl.abort();
                return await invalidate(range.identity, url + ": range no longer available (416)");
            }
            if (!resp.ok) throw new Error(`${url}: HTTP ${resp.status}`);
            kick();
            if (range) {
                const encoding = resp.headers.get("Content-Encoding");
                if (encoding && encoding.toLowerCase() !== "identity") throw new Error(url + ": unexpected archive encoding");
                const identity = range.identity;
                const tag = resp.headers.get("ETag");
                if (identity.invalid || (identity.etag !== undefined && identity.etag !== tag)) {
                    ctl.abort();
                    return await invalidate(identity, url + ": archive changed");
                }
                identity.etag = tag;
                if (resp.status === 200 || (resp.status === 206 && range.length === expected)) {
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
                if (!range && expected !== undefined) progress(all.byteLength);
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
                if (!range && expected !== undefined) progress(value.byteLength);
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
            if (!range && expected !== undefined && counted) progress(-counted);
            throw e;
        } finally {
            signal?.removeEventListener("abort", abort);
            downloads.signal.removeEventListener("abort", abort);
            clearTimeout(timer);
        }
    }

    async function read(url, expected, range, hash) {
        for (let i = 0; ; i++) {
            try {
                const bytes = await readOnce(url, i === 0 ? "default" : "reload", expected, range);
                if (hash) await verify(bytes, hash, url);
                return bytes;
            } catch (e) {
                if (range?.signal?.aborted) throw range.signal.reason;
                const transient = e instanceof TransientFetch || e?.name === "TypeError";
                const retry = transient || e?.name === "AbortError" || (i === 0 && e instanceof ShortRangeError);
                if (downloads.signal.aborted || !retry) throw e;
                if (i + 1 >= TRIES) {
                    if (e?.name === "AbortError") throw new Error(ru
                        ? "Время загрузки истекло. Проверьте соединение и повторите попытку."
                        : "Download timed out. Check the connection and try again.",{cause:e});
                    if (e?.name === "TypeError") {
                        throw new Error(ru
                            ? "Не удалось загрузить данные игры. Проверьте сеть, CORS, перенаправления и сжатие архива."
                            : "Download failed. Check the connection, CORS, redirects and archive encoding.",{cause:e});
                    }
                    throw e;
                }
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
        const identity = { generation, path: file.path, size: file.size, sha256: file.sha256 };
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
                        let retained = false;
                        try {
                            // Older exports and non-secure contexts still verify the table and each decoded entry in Go.
                            await verify(bytes, identity.sha256, identity.path);
                            if (!full && !identity.invalid && !owner.aborted) {
                                full = bytes;
                                retained = true;
                                ready.clear();
                            }
                        } catch (error) {
                            identity.invalid = true;
                            throw error;
                        } finally {
                            if (!retained) fullBytes -= bytes.length;
                        }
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

    const catalogURL = `data/files.json?v=${build}`;
    async function catalog() {
        return JSON.parse(new TextDecoder().decode(await read(catalogURL)));
    }

    async function invalidate(identity, reason) {
        identity.invalid = true;
        identity.refresh ??= (async () => {
            try {
                const index = JSON.parse(new TextDecoder().decode(await readOnce(catalogURL, "reload")));
                const current = index.files.find(f => f.path === identity.path);
                if (index.generation !== identity.generation || !current || current.size !== identity.size ||
                    current.sha256 !== identity.sha256) return "new game version available";
                return "check archive size and server range support";
            } catch {
                return "cannot verify the current game version";
            }
        })();
        throw new Error(reason + ", reload the catalog (" + await identity.refresh + ")");
    }

    async function each(items, fn) {
        let next = 0;
        const worker = async () => {
            while (next < items.length) await fn(items[next++]);
        };
        await Promise.all(Array.from({ length: Math.min(PARALLEL, items.length) }, worker));
    }

    return {catalog, archiveReader, read, each, indexLimit, cancel: () => downloads.abort()};
}
