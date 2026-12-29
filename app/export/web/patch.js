// Reuse verified bytes from the active worker without changing its cache.
const inventory = new URL(".inventory", self.registration.scope);

async function boundedBlob(response, limit) {
    const reader = response.body.getReader();
    const parts = [];
    let size = 0;
    for (;;) {
        const {done,value} = await reader.read();
        if (done) return new Blob(parts);
        size += value.length;
        if (size > limit) {
            await reader.cancel();
            throw Error("Offline file exceeds limit");
        }
        parts.push(value);
    }
}

async function previousInstallation() {
    const active = self.registration.active;
    if (!active) return;
    const version = new URL(active.scriptURL).searchParams.get("v");
    if (!/^[a-f0-9]{64}$/.test(version) || version === revision) return;
    const cacheName = prefix + version;
    try {
        const response = await caches.match(inventory, {cacheName});
        if (!response) return;
        const index = await boundedBlob(response, 2 * 1048576);
        const previous = JSON.parse(await index.text());
        const objects = new Map(), blocks = new Map();
        let bytes = 0, count = 0;
        for (const file of previous) {
            const url = new URL(file.url, scope);
            if (!url.href.startsWith(scope) || !Number.isSafeInteger(file.size) ||
                file.size < 0 || file.size > 64 * 1048576 || (bytes += file.size) > 128 * 1048576) return;
            objects.set(file.sha256, url.href);
            for (const block of file.blocks || []) {
                if (++count > 8192) return;
                blocks.set(block.sha256, {offset:block.offset, bytes:block.bytes, url:url.href, size:file.size});
            }
        }
        return {objects, blocks, cacheName};
    } catch {
        return;
    }
}

async function reusableFile(previous, file) {
    const key = previous?.objects.get(file.sha256);
    if (!key) return;
    try {
        return await checked(await caches.match(key, {cacheName:previous.cacheName}), file);
    } catch {
        // A stale or damaged match is a cache miss.
    }
}

async function reusableBlocks(previous, file) {
    if (!previous || !file.blocks?.length) return;
    const parts = [], missing = [];
    const sources = new Map();
    for (const block of file.blocks) {
        const old = previous.blocks.get(block.sha256);
        if (old?.bytes === block.bytes && Number.isSafeInteger(old.offset) &&
            old.offset >= 0 && old.offset <= old.size - block.bytes) {
            let blob = sources.get(old.url);
            if (!blob) {
                const response = await caches.match(old.url, {cacheName:previous.cacheName});
                if (!response) return;
                blob = await boundedBlob(response, old.size);
                if (blob.size !== old.size) return;
                sources.set(old.url,blob);
            }
            parts.push(blob.slice(old.offset, old.offset + old.bytes));
        } else {
            const tail = missing.at(-1);
            if (tail && tail.at + tail.length === block.offset) {
                tail.length += block.bytes;
            } else {
                missing.push({at:block.offset, length:block.bytes, index:parts.length});
                parts.push(null);
            }
        }
    }
    if (missing.length > 64 || !parts.some(Boolean)) return;
    return {parts, missing};
}

async function patchArchive(previous, file) {
    let plan;
    try {
        plan = await reusableBlocks(previous, file);
    } catch {
        return;
    }
    if (!plan) return;
    const delivery = aegoDelivery("", () => {}, {base:"../", stall:60000});
    const reader = delivery.archiveReader({
        path:file.url.slice("data/".length), size:file.size, sha256:file.sha256
    }, revision);
    for (const range of plan.missing) {
        plan.parts[range.index] = await reader.read(range.at, range.length);
    }
    // A matching block ID is only a hint. Check the entire reconstruction before publishing it.
    const blob = new Blob(plan.parts);
    if (blob.size !== file.size) return;
    const hash = await checksum(await blob.arrayBuffer());
    if (hash === file.sha256) return blob;
}
