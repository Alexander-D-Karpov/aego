// The export prepends an immutable file list and revision to this worker.
const scope = self.registration.scope;
const prefix = "aego-game:" + scope + "#";
const name = prefix + revision;
const entries = new Map(files.map(file => [new URL(file.url, scope).href, file]));
const index = new URL("index.html", scope).href;
const total = files.reduce((sum, file) => sum + file.size, 0);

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

function validateInstallation() {
    const params = new URL(self.location.href).searchParams;
    const old = self.registration.active;
    const active = old && new URL(old.scriptURL).searchParams;
    for (const key of ["project","code"]) {
        const value = gameIdentity[key];
        if (!/^[a-f0-9]{64}$/.test(value) || params.get(key) !== value ||
            (active && active.get(key) !== value)) throw Error("Incompatible game installation");
    }
    if (params.get("v") !== revision || entries.size !== files.length ||
        !Number.isSafeInteger(total) || total > 128 * 1048576) throw Error("Invalid offline catalog");
    for (const [url,file] of entries) {
        if (!url.startsWith(scope) || !/^(?:[a-zA-Z0-9_-]+\.[a-z]+(?:\?v=[a-f0-9]+)?|data\/(?:files\.json|manifest\.aetext)\?v=[a-f0-9]+|data\/[a-f0-9]{64}\.aepak)$/.test(file.url) ||
            !/^[a-f0-9]{64}$/.test(file.sha256) || !Number.isSafeInteger(file.size) ||
            file.size < 0 || file.size > 64 * 1048576) throw Error("Invalid offline file");
    }
}

async function stage(repair) {
    validateInstallation();
    const cache = await caches.open(name);
    try {
        const previous = repair ? null : await previousInstallation();
        let received = 0;
        for (const [url, file] of entries) {
            let valid = false;
            if (repair) {
                try {
                    await checked(await cache.match(url), file);
                    valid = true;
                } catch {
                    // Re-fetch only missing or damaged files of this exact revision.
                }
            }
            if (!valid) {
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
        if (!repair) await caches.delete(name);
        throw err;
    }
}

self.addEventListener("install", e => e.waitUntil(stage(false)));

let repairing;
self.addEventListener("message", e => {
    const port = e.ports[0];
    if (!port || !installer(e.source) || e.data?.repair !== revision) return;
    repairing ??= stage(true).finally(() => { repairing = null; });
    e.waitUntil(repairing.then(() => port.postMessage(true), () => port.postMessage(false)));
});

// Let the browser finish sessions using the previous worker before retiring its files.
self.addEventListener("activate", e => e.waitUntil((async () => {
    for (const key of await caches.keys()) {
        if (key.startsWith(prefix) && key !== name) await caches.delete(key);
    }
})()));

let lastArchive;
async function serve(request, url, file) {
    let blob;
    try {
        if (lastArchive?.url === url) {
            blob = lastArchive.blob;
        } else {
            const cached = await caches.match(url, {cacheName:name});
            blob = await checked(cached, file);
            if (file.url.endsWith(".aepak")) lastArchive = {url, blob};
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

self.addEventListener("fetch", e => {
    const url = e.request.url;
    if (!url.startsWith(scope) || e.request.method !== "GET") return;
    const key = url === scope ? index : url;
    const file = entries.get(key);
    e.respondWith(file ? serve(e.request, key, file) : new Response(null, {status:404}));
});
