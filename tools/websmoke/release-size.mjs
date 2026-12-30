import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { gunzipSync } from "node:zlib";
import { chromium } from "playwright-core";

const dir = path.resolve(process.argv[2]);
const root = path.join(dir, "site");
const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".html": "text/html", ".json": "application/json" };
const probes = new Map([["minimal.wasm", path.join(dir, "minimal.wasm")]]);
for (const name of ["play/aego.wasm", "try/aego-docs.wasm", "try/story.wasm", "play/audio-mixer.wasm"]) {
    probes.set("docs/" + name, path.join(dir, "docs", name));
}
const sent = new Map();
const server = http.createServer((req, res) => {
    const name = new URL(req.url, "http://localhost").pathname.slice(1) || "index.html";
    const file = probes.get(name) ?? path.resolve(root, name);
    if (!probes.has(name) && !file.startsWith(root + path.sep)) return res.writeHead(404).end();
    const gzip = fs.existsSync(file + ".gz") && /\bgzip\b/.test(req.headers["accept-encoding"] ?? "");
    const source = gzip ? file + ".gz" : file;
    const stat = fs.statSync(source, { throwIfNoEntry: false });
    if (!stat?.isFile()) return res.writeHead(404).end();
    res.setHeader("Content-Length", stat.size);
    res.setHeader("Content-Type", types[path.extname(name)] ?? "application/octet-stream");
    if (gzip) res.setHeader("Content-Encoding", "gzip");
    res.on("finish", () => sent.set(name, (sent.get(name) ?? 0) + stat.size));
    fs.createReadStream(source).pipe(res);
});

function checkHeaders(response, bytes) {
    assert.equal(response.status(), 200);
    assert.equal(response.headers()["content-type"], "application/wasm");
    assert.equal(response.headers()["content-encoding"], "gzip");
    assert.equal(Number(response.headers()["content-length"]), bytes);
}

async function checkBody(page, base, name, file) {
    const response = await page.request.get(base + name, { headers: { "Accept-Encoding": "gzip" } });
    const packed = fs.readFileSync(file + ".gz");
    checkHeaders(response, packed.length);
    const decoded = gunzipSync(packed);
    assert.ok(decoded.equals(fs.readFileSync(file)));
    assert.ok((await response.body()).equals(decoded));
    await response.dispose();
    return { packed: packed.length, decoded: decoded.length };
}

function transferred() {
    return [...sent.values()].reduce((total, n) => total + n, 0);
}

await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
let browser;
try {
    const base = "http://127.0.0.1:" + server.address().port + "/";
    browser = await chromium.launch({
        executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
        args: ["--mute-audio", "--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
    });
    const page = await browser.newPage({ viewport: { width: 1280, height: 720 } });
    for (const [name, file] of probes) console.log(name, await checkBody(page, base, name, file));
    const sizes = await checkBody(page, base, "game.wasm", path.join(root, "game.wasm"));
    sent.clear();
    const wasm = page.waitForResponse(r => new URL(r.url()).pathname === "/game.wasm");
    await page.goto(base);
    checkHeaders(await wasm, sizes.packed);
    await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 5, null, { timeout: 60000 });
    const initial = transferred();
    const { stats, received, decoded } = await page.evaluate(() => {
        const canvas = document.getElementById("game");
        if (!canvas.getContext("webgl2")) throw Error("the stock player did not start with WebGL2");
        const entry = performance.getEntriesByType("resource").find(r => new URL(r.name).pathname === "/game.wasm");
        return { stats: JSON.parse(aegoGame.stats()), received: entry.encodedBodySize, decoded: entry.decodedBodySize };
    });
    assert.equal(received, sizes.packed);
    assert.equal(decoded, sizes.decoded);
    assert.equal(sent.get("game.wasm"), received);
    assert.ok(initial >= received && stats.heapBytes > 0, JSON.stringify(stats));
    const start = await page.evaluate(() => aegoGame.frames());
    await page.keyboard.down("ArrowRight");
    await page.waitForFunction(n => aegoGame.frames() >= n + 30, start);
    await page.keyboard.up("ArrowRight");
    const files = fs.readdirSync(root, { recursive: true }).map(name => fs.statSync(path.join(root, name)));
    console.log(JSON.stringify({
        chromium: browser.version(), renderer: stats.renderer, heap: stats.heapBytes,
        initial, afterInput: transferred() - initial, served: Object.fromEntries(sent),
        diskWithEncodings: files.reduce((n, f) => n + (f.isFile() ? f.size : 0), 0),
    }));
} finally {
    await browser?.close();
    server.close();
}
