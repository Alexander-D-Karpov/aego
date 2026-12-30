// The export prepends an immutable file list and revision to this worker.
const scope = self.registration.scope;
const prefix = "aego-game:" + scope + "#";
const name = prefix + revision;
const entries = new Map(files.map(file => [new URL(file.url, scope).href, file]));
const index = new URL("index.html", scope).href;
const total = files.reduce((sum, file) => sum + file.size, 0);
const params = new URL(self.location.href).searchParams;
const fallback = params.get("previous");
const previousURL = new URL("previous/",scope).href;
const confirmed = new URL(".ready",scope);

function contentType(url) {
    const path = new URL(url).pathname;
    if (path.endsWith(".wasm")) return "application/wasm";
    if (path.endsWith(".js")) return "text/javascript";
    if (path.endsWith(".html")) return "text/html; charset=utf-8";
    if (path.endsWith(".json")) return "application/json";
    if (path.endsWith(".png")) return "image/png";
    return "application/octet-stream";
}

async function checksum(bytes) {
    const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
    return Array.from(hash, b => b.toString(16).padStart(2, "0")).join("");
}

async function checked(response, file) {
    if (!response || response.status !== 200 || !response.body) throw Error(file.url);
    const blob = await boundedBlob(response, file.size);
    if (blob.size !== file.size || await checksum(await blob.arrayBuffer()) !== file.sha256) throw Error(file.url);
    return blob.slice(0, blob.size, contentType(new URL(file.url, scope)));
}

async function download(cache, url, file) {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 60000);
    try {
        const source = new URL("../" + file.url, scope);
        const response = await fetch(source, {cache: "no-store", redirect: "error", signal: controller.signal});
        const blob = await checked(response, file);
        await cache.put(url, new Response(blob));
    } finally {
        clearTimeout(timeout);
    }
}

const setup = new URL("../offline.html", scope).href;
function installer(client) {
    return client?.url?.split(/[?#]/)[0] === setup;
}

async function validateInstallation() {
    const old = self.registration.active;
    const active = old && new URL(old.scriptURL).searchParams;
    for (const key of ["project","code"]) {
        const value = gameIdentity[key];
        if (!/^[a-f0-9]{64}$/.test(value) || params.get(key) !== value ||
            (active && active.get(key) !== value)) throw Error("Incompatible game installation");
    }
    if (params.get("v") !== revision || entries.size !== files.length ||
        params.get("catalog") !== await checksum(await new Blob([JSON.stringify(files)]).arrayBuffer()) ||
        !Number.isSafeInteger(total) || total > 128 * 1048576) throw Error("Invalid offline catalog");
    if (fallback) {
        const hash = params.get("previousCatalog");
        const matches = (id,key) => active?.get(id) === fallback && active.get(key) === hash;
        if (fallback === revision || !/^[a-f0-9]{64}$/.test(fallback) || !/^[a-f0-9]{64}$/.test(hash) ||
            !(matches("v","catalog") || matches("previous","previousCatalog"))) throw Error("Invalid fallback");
    }
    for (const [url,file] of entries) {
        if (!url.startsWith(scope) || !/^(?:[a-zA-Z0-9_-]+\.[a-z]+(?:\?v=[a-f0-9]+)?|data\/(?:files\.json|manifest\.aetext)\?v=[a-f0-9]+|data\/[a-f0-9]{64}\.aepak)$/.test(file.url) ||
            !/^[a-f0-9]{64}$/.test(file.sha256) || !Number.isSafeInteger(file.size) ||
            file.size < 0 || file.size > 64 * 1048576) throw Error("Invalid offline file");
    }
}

async function stage(repair) {
    await validateInstallation();
    const active = self.registration.active;
    const installed = active && new URL(active.scriptURL).searchParams;
    const reused = repair || installed?.get("v") === revision || installed?.get("previous") === revision;
    const cache = await caches.open(name);
    try {
        const previous = repair ? null : await previousInstallation();
        let received = 0;
        for (const [url, file] of entries) {
            const saved = await cache.match(url);
            if (!saved || !await checked(saved,file).catch(()=>null)) {
                const blob = await reusableFile(previous, file) || await patchArchive(previous, file);
                if (blob) await cache.put(url, new Response(blob));
                else await download(cache, url, file);
            }
            received += file.size;
            for (const client of await self.clients.matchAll({includeUncontrolled:true, type:"window"})) {
                if (installer(client)) client.postMessage({received, revision});
            }
        }
        await cache.put(inventory, new Response(JSON.stringify(files)));
    } catch (err) {
        if (!reused && (!active || !interrupted(err))) await caches.delete(name);
        throw err;
    }
}

function failureCode(err) {
    const cause = err?.cause || err;
    if (cause?.name === "QuotaExceededError") return "quota";
    if (cause?.name === "SecurityError" || cause?.name === "NotAllowedError") return "denied";
    if (interrupted(err)) return "transfer";
    return cause?.name === "Error" ? "invalid" : "storage";
}

async function install() {
    try {
        await stage(false);
    } catch (err) {
        const error = failureCode(err);
        const clients = await self.clients.matchAll({includeUncontrolled:true, type:"window"});
        for (const client of clients) {
            if (installer(client)) client.postMessage({error, revision});
        }
        throw err;
    }
}

self.addEventListener("install", e => e.waitUntil(install()));

function interrupted(err) {
    return ["TypeError","AbortError"].includes((err.cause || err).name);
}

async function confirmTrial() {
    const cache = await caches.open(name);
    if (await cache.match(confirmed)) return;
    await cache.put(confirmed,new Response(revision));
    if (!fallback || self.registration.installing || self.registration.waiting) return;
    const users = await self.clients.matchAll({type:"window"});
    if (!users.some(user=>user.url.startsWith(previousURL))) await caches.delete(prefix+fallback);
}

let repairing;
self.addEventListener("message", e => {
    if ((e.source?.url === scope || e.source?.url === index) &&
        e.data?.started && entries.has(scope+"loader.js?v="+e.data.started)) {
        e.waitUntil(confirmTrial());
        return;
    }
    const port = e.ports[0];
    if (!port || !installer(e.source) || e.data?.repair !== revision) return;
    repairing ??= stage(true).finally(() => { repairing = null; });
    e.waitUntil(repairing.then(() => port.postMessage(true), err => port.postMessage({error:failureCode(err)})));
});

// Activation ends old sessions, but the replacement still needs to render its first frame.
self.addEventListener("activate", e => e.waitUntil((async () => {
    for (const key of await caches.keys()) {
        if (key.startsWith(prefix) && key !== name && key !== prefix+fallback) await caches.delete(key);
    }
})()));

let lastArchive;
async function serve(request, url, file, cacheName) {
    let blob;
    try {
        if (lastArchive?.url === url && lastArchive.cacheName === cacheName) {
            blob = lastArchive.blob;
        } else {
            const cached = await caches.match(url, {cacheName});
            blob = await checked(cached, file);
            if (file.url.endsWith(".aepak")) lastArchive = {url, blob, cacheName};
        }
    } catch {
        return new Response("Offline files unavailable. Reinstall from ../offline.html", {status:503});
    }
    const headers = {"Accept-Ranges":"bytes", "ETag":'"' + file.sha256 + '"', "Content-Type":blob.type,
        "Content-Length":String(blob.size), "Cache-Control":"no-store"};
    const range = request.headers.get("Range");
    if (!range) return new Response(blob, {headers});
    const match = /^bytes=(\d+)-(\d+)$/.exec(range);
    const start = Number(match?.[1]), end = Number(match?.[2]);
    if (!match || start > end || end >= blob.size)
        return new Response(null, {status:416, headers:{"Content-Range":"bytes */" + blob.size}});
    headers["Content-Length"] = String(end - start + 1);
    headers["Content-Range"] = "bytes " + start + "-" + end + "/" + blob.size;
    return new Response(blob.slice(start, end + 1), {status:206, headers});
}

async function servePrevious(request) {
    const cacheName = prefix+fallback;
    try {
        const response = await caches.match(inventory,{cacheName});
        const bytes = await boundedBlob(response,2*1048576);
        if (await checksum(await bytes.arrayBuffer()) !== params.get("previousCatalog")) throw Error("Invalid inventory");
        const path = request.url.slice(previousURL.length) || "index.html";
        const file = JSON.parse(await bytes.text()).find(item=>item.url===path);
        if (file) return serve(request,scope+path,file,cacheName);
        return new Response(null,{status:404});
    } catch {
        return new Response("Previous version unavailable.",{status:503});
    }
}

// A browser restart can discard the waiting worker while keeping its staged files.
async function lastWorkingGame() {
    if (fallback && !await caches.match(confirmed, {cacheName:name})) {
        return Response.redirect(previousURL);
    }
    return Response.redirect(scope);
}

self.addEventListener("fetch", e => {
    const url = e.request.url;
    if (!url.startsWith(scope) || e.request.method !== "GET") return;
    if (url === scope+"last/") {
        e.respondWith(lastWorkingGame());
        return;
    }
    if (fallback && url.startsWith(previousURL)) {
        e.respondWith(servePrevious(e.request));
        return;
    }
    const key = url === scope ? index : url;
    const file = entries.get(key);
    e.respondWith(file ? serve(e.request, key, file, name) : new Response(null, {status:404}));
});
