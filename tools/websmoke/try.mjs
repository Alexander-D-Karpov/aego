import fs from "node:fs";
import { verifyEditedArchive } from "./try-archive.mjs";
import http from "node:http";
import path from "node:path";
import { chromium, firefox } from "playwright-core";
import pixelmatch from "pixelmatch";
import pngjs from "pngjs";
import { installTrafficProbe, summarizeTraffic, measureTrafficFrames } from "./traffic.mjs";
import { pauseAtMaterialFlash } from "./try-pulse.mjs";

const { PNG } = pngjs;

const opts = Object.fromEntries(
    process.argv.slice(2).map((a) => {
        const [k, v] = a.replace(/^--/, "").split("=");
        return [k, v ?? "true"];
    }),
);
const measureOnly = opts["measure-only"] === "true";
const site = path.resolve(opts.site ?? "../../site");
const executablePath = process.env.CHROMIUM || "/usr/bin/chromium";
const mime = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".wasm": "application/wasm", ".json": "application/json" };
const goldenDir = path.resolve(opts.golden ?? "golden");
const update = opts.update === "true";
const failures = [];

function fail(msg) {
    failures.push(msg);
    console.error("FAIL " + msg);
}

function serve(root) {
    return new Promise((resolve) => {
        const srv = http.createServer((req, res) => {
            let p = decodeURIComponent(new URL(req.url, "http://local").pathname);
            if (p.endsWith("/")) p += "index.html";
            const file = path.join(root, p);
            if (!file.startsWith(root) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) {
                res.writeHead(404);
                res.end();
                return;
            }
            res.writeHead(200, { "Content-Type": mime[path.extname(file)] || "application/octet-stream" });
            fs.createReadStream(file).pipe(res);
        });
        srv.listen(0, "127.0.0.1", () => resolve(srv));
    });
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function startTry(url) {
    await page.goto(base + url);
    await page.waitForSelector(".try .try-stage");
    await page.evaluate(() => {
        const b = document.querySelector(".try .try-start");
        if (b) b.click();
    });
    await page.waitForFunction(
        () => {
            const s = document.querySelector(".try .try-status");
            if (s && s.classList.contains("error")) throw new Error(s.textContent);
            if (!globalThis.aegoDocs || !globalThis.aegoDocs.call) return false;
            const r = JSON.parse(globalThis.aegoDocs.call("state", "{}"));
            return r.state && r.state.frames >= 30;
        },
        null,
        { timeout: 120000, polling: 100 },
    );
}

const frameNow = async () => (await call("state")).state.frames;

async function clickTryCanvas() {
    const canvas = page.locator(".try canvas");
    // Guide examples can be below the viewport. Pointer coordinates from an unscrolled bounding box do not represent a click on the canvas.
    await canvas.scrollIntoViewIfNeeded();
    const box = await canvas.boundingBox();
    if (!box) throw new Error("Try canvas has no clickable bounds");
    await page.mouse.click(box.x + box.width * 0.2, box.y + box.height * 0.5);
}

async function clickTryInspector() {
    const canvas = page.locator(".try canvas");
    await canvas.scrollIntoViewIfNeeded();
    const box = await canvas.boundingBox();
    const viewport = (await call("viewport")).viewport;
    if (!box || !viewport || viewport.x + viewport.width + 20 >= viewport.canvasWidth || viewport.y + 10 >= viewport.canvasHeight)
        throw new Error("Try Inspector is not beside the Game View");
    await canvas.click({ position: {
        x: (viewport.x + viewport.width + 20) * box.width / viewport.canvasWidth,
        y: (viewport.y + 10) * box.height / viewport.canvasHeight,
    } });
}

async function runningAfterRestart(previous = -1, frames = 30) {
    await page.waitForFunction(({ previous, frames }) => {
        const status = document.querySelector(".try .try-status");
        if (status?.classList.contains("error")) throw new Error(status.textContent);
        if (!globalThis.aegoDocs?.call) return false;
        const state = JSON.parse(globalThis.aegoDocs.call("state", "{}")).state;
        return state?.running && !state.paused && state.frames >= frames && state.restarts > previous;
    }, { previous, frames }, { timeout: 120000, polling: 100 });
}

async function inspect(component, expected) {
    const result = await call("inspect", { component, fields: Object.keys(expected) });
    if (result.error || !result.inspection?.runtimeExecuting) throw new Error(`${component} inspection: ${JSON.stringify(result)}`);
    for (const [name, want] of Object.entries(expected)) {
        if (result.inspection.observables?.[name] !== want)
            throw new Error(`${name}: expected ${JSON.stringify(want)}, got ${JSON.stringify(result.inspection.observables?.[name])}`);
    }
}

async function golden(name, shot) {
    const file = path.join(goldenDir, name + ".png");
    if (update) {
        fs.mkdirSync(goldenDir, { recursive: true });
        fs.writeFileSync(file, PNG.sync.write(shot));
        console.log("wrote " + file);
        return;
    }
    if (!fs.existsSync(file)) {
        fail(`${name}: no golden, run make web-smoke-update`);
        return;
    }
    const want = PNG.sync.read(fs.readFileSync(file));
    if (want.width !== shot.width || want.height !== shot.height) {
        fail(`${name}: ${shot.width}x${shot.height}, golden ${want.width}x${want.height}`);
        return;
    }
    const n = pixelmatch(want.data, shot.data, null, want.width, want.height, { threshold: 0.1 });
    const pct = (n * 100) / (want.width * want.height);
    if (pct > 2) {
        fs.writeFileSync(path.join(goldenDir, `actual-${name}.png`), PNG.sync.write(shot));
        fail(`${name}: ${pct.toFixed(2)}% of pixels differ`);
        return;
    }
    console.log(`${name}: ${pct.toFixed(3)}% of pixels differ`);
}

// The browser's muted sink still exposes the real mixer's output level.
async function audible() {
    await page.waitForFunction(() => {
        const meter = JSON.parse(globalThis.aegoAudioStats());
        return meter.running && meter.out > 0;
    }, null, { timeout: 10000 });
}

// The worklet reports cumulative RMS and consumed stereo frames. Subtract their energies to measure only the samples played after each edit.
async function currentRMS() {
    const read = () => page.evaluate(() => JSON.parse(globalThis.aegoAudioStats()));
    const first = await read();
    await page.waitForFunction(min => JSON.parse(globalThis.aegoAudioStats()).consumed >= min,
        first.consumed + first.rate / 2, { timeout: 10000 });
    const last = await read();
    const energy = last.rms ** 2 * last.consumed - first.rms ** 2 * first.consumed;
    return Math.sqrt(Math.max(0, energy) / (last.consumed - first.consumed));
}

async function sound() {
    await startTry("/ref/audio.AudioSource2D.html");
    await clickTryCanvas();
    const component = "audio.AudioSource2D";
    const fields = (playing) => ({ [`${component}.PlayOnStart`]: playing, [`${component}.Playing`]: playing });
    await inspect(component, fields(false));
    const previous = (await call("state")).state.restarts;
    const edited = await call("set", { component, field: "PlayOnStart", value: 1 });
    if (edited.error) throw new Error("audio source edit: " + edited.error);
    await runningAfterRestart(previous);
    await inspect(component, fields(true));
    await audible();
    const reset = await call("reset");
    if (reset.error) throw new Error("audio source reset: " + reset.error);
    await runningAfterRestart();
    await inspect(component, fields(false));
    if (await currentRMS() > 0.0001) throw new Error("AudioSource2D still emits sound after Reset");
    console.log("try: AudioSource2D starts and resets the audible loop");

    for (const id of ["AudioListener2D", "AudioZone2D"]) {
        await startTry("/ref/audio." + id + ".html");
        await clickTryCanvas();
        await audible();
        const before = await currentRMS();
        const zone = id === "AudioZone2D";
        const restarts = (await call("state")).state.restarts;
        const result = await call("set", { component: "audio." + id, field: zone ? "Gain" : "Active", value: zone ? 0.75 : 0 });
        if (result.error) throw new Error(id + ": " + result.error);
        await runningAfterRestart(restarts);
        const after = await currentRMS();
        if (!(before > 0 && after > 0 && (zone ? after > before * 2 : after < before * 0.8))) {
            throw new Error(id + " unexpected RMS change: " + before + " -> " + after);
        }
        console.log("try:", id, "RMS", before.toFixed(4), "->", after.toFixed(4));
    }

    await startTry("/audio.html");
    await clickTryCanvas();
    await sleep(1500);
    const st = JSON.parse(await page.evaluate(() => globalThis.aegoAudioStats()));
    if (!st.running || !(st.rms > 0)) fail(`audio guide is silent: ${JSON.stringify(st)}`);
    else console.log(`try: original audio guide plays through muted browser, rms ${st.rms.toFixed(3)}`);
}

async function cameraZoneTravel() {
    const component = "camera.CameraZone2D";
    const field = component + ".Camera.ActiveName";
    for (const prefix of ["", "/ru"]) {
        await startTry(prefix + "/ref/" + component + ".html");
        await inspect(component, {[field]: "West shot", "node:Courier:Node.X": 0});
        await clickTryCanvas();
        for (const [key, camera, x] of [["o", "East shot", 5], ["p", "Wide shot", 9], ["i", "West shot", 1]]) {
            await page.keyboard.press(key);
            await page.waitForFunction(({component, field, camera, x}) => {
                const position = "node:Courier:Node.X";
                const result = JSON.parse(aegoDocs.call("inspect", JSON.stringify({component, fields: [field, position]})));
                if (result.error) throw new Error(result.error);
                const state = result.inspection.observables;
                return state[field] === camera && state[position] === x;
            }, {component, field, camera, x}, {timeout: 15000});
        }
        await page.click(".try .try-reset");
        await runningAfterRestart();
        await inspect(component, {[field]: "West shot", "node:Courier:Node.X": 0});
        console.log("CameraZone2D keyboard traversal and Reset passed", prefix || "/en");
    }
}

async function retryFailedBoot() {
    let attempts = 0;
    const route = "**/try/aego-docs.wasm*";
    await page.route(route, request => {
        attempts++;
        return attempts === 1
            ? request.fulfill({status: 200, contentType: "application/wasm", body: "incomplete build"})
            : request.continue();
    });
    try {
        await page.goto(base + "/ru/ref/camera.CameraZone2D.html");
        const block = page.locator(".try").first();
        // On a warm page scrolling starts the runtime, so a click can retry before we inspect the failure.
        const warm = await page.evaluate(() => globalThis.aegoRuntimeCached("try", "aego-docs.wasm"));
        if (warm) await block.locator(".try-stage").scrollIntoViewIfNeeded();
        else await block.locator(".try-start").click();
        await block.locator(".try-status.error").waitFor();
        if (attempts !== 1 || await block.getAttribute("data-state") !== "failed")
            throw new Error("Corrupt WASM did not fail the first boot");
        const firstURL = page.url();
        const required = await block.getAttribute("data-required-assets");
        if (!required) throw new Error("Demo has no dependency manifest");
        const absent = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee";
        await block.evaluate((b, id) => { b.dataset.requiredAssets = JSON.stringify([id]); }, absent);
        await block.locator(".try-start").click();
        await block.locator(".try-status.error").filter({hasText: absent}).waitFor({timeout: 120000});
        if (await block.getAttribute("data-state") !== "failed") throw new Error("Missing dependency did not fail preparation");
        await block.evaluate((b, deps) => { b.dataset.requiredAssets = deps; }, required);
        await block.locator(".try-start").click();
        await runningAfterRestart();
        await inspect("camera.CameraZone2D", {"camera.CameraZone2D.Camera.ActiveName": "West shot"});
        if (page.url() !== firstURL || attempts !== 2 || await block.locator(".try-status.error").count())
            throw new Error("Retry did not restore the same Try block");
        await page.waitForSelector('.try[data-state="running"]');
        await call("play");
        await page.waitForSelector('.try[data-state="paused"]');
        await call("play");
        await page.waitForSelector('.try[data-state="running"]');
        console.log("Try recovered from corrupt WASM and a missing dependency, then paused and resumed");
    } finally {
        await page.unroute(route);
    }
}

async function guidedMovement() {
    for (const prefix of ["", "/ru"]) {
        await startTry(prefix + "/ref/gameplay.Motion2D.html");
        const panel = page.locator(".try-experiment");
        const run = panel.locator(".try-run");
        const choices = panel.locator("select");
        const output = panel.locator("output");
        const target = await choices.locator('[data-action="run"]').evaluate(option => option.index);
        await choices.selectOption({index: target});
        await run.click();
        await page.waitForFunction(() => document.querySelector(".try-experiment select")?.disabled === false, null, {timeout: 60000});
        const text = await output.innerText();
        if (!text.includes(prefix ? "До → После" : "Before → After") || !/Velocity.*→ \[7,0\]/.test(text) || !/Method.Count:Move.*→ 32/.test(text))
            throw new Error("Movement experiment did not produce the live velocity and method count: " + text);
        if ((await call("state")).control.enabled) throw new Error("Movement experiment retained control");
        await page.click(".try .try-reset");
        if (await output.innerText()) throw new Error("Reset retained stale experiment results");
        await run.click();
        await page.click(".try .try-reset");
        const {control} = await call("state");
        if (control.enabled || control.remaining || await choices.isDisabled() || await output.innerText())
            throw new Error("Reset did not cancel a running experiment");
        console.log(prefix || "/en", "movement experiment, method count and reset passed");
    }
}

async function healthEventLog() {
    for (const prefix of ["", "/ru"]) {
        await startTry(prefix + "/ref/gameplay.Health.html");
        const block = page.locator(".try").first();
        const panel = block.locator(".try-events");
        await panel.locator("summary").click();
        await clickTryCanvas();
        await page.keyboard.down("i");
        try {
            await page.waitForFunction(() => JSON.parse(aegoDocs.call("events", "{}")).events?.some(
                event => event.name === "gameplay.Health.Damaged" && event.count === "1" &&
                    event.args.includes("amount=1") && event.args.includes("source=" + event.source) && BigInt(event.tick) > 0n
            ));
        } finally {
            await page.keyboard.up("i");
        }
        await panel.locator("pre").filter({hasText:"gameplay.Health.Damaged"}).waitFor();
        await block.locator(".try-reset").click();
        await page.waitForFunction(() => !document.querySelector(".try .try-events pre").textContent.includes("gameplay.Health.Damaged"));
    }
}

async function aqueductAuthoring() {
    const component = "tiles.Tilemap2D";
    const masonry = "aef20000000000000000000000000002";
    const checks = [
        ["paint", "Map.CellTileset:0,-4", masonry],
        ["lock", "Map.KeystonePinned", true],
        ["elevation", "Map.LogicalCells", 22],
        ["cave", "CaveBakeData.SHA256", "fc2ec079542950af7b6b2774cae10b990313a8a05d940c34aa5953bf7d571328"],
        ["tiled", "Map.CellTileset:-5,-4", masonry],
        ["ldtk", "Map.LogicalCells", 3],
    ];
    for (const prefix of ["", "/ru"]) {
        console.log("Opening aqueduct " + (prefix || "/en"));
        await startTry(prefix + "/ref/" + component + ".html");
        const block = page.locator(".try").first();
        for (const [tool, suffix, expected] of checks) {
            const button = block.locator(`[data-tile-tool="${tool}"]`);
            const before = (await call("state")).state.restarts;
            await button.click();
            console.log("Checking aqueduct " + tool);
            await runningAfterRestart(before, 2);
            await inspect(component, {[`${component}.${suffix}`]: expected});
            if (tool === "ldtk") {
                const entry = await block.getAttribute("data-example-entry");
                const snapshot = (await call("text")).text;
                const [download] = await Promise.all([
                    page.waitForEvent("download"), block.locator(".try-edited-project").click(),
                ]);
                const file = await download.path();
                const files = verifyEditedArchive(file, entry, snapshot);
                if (!files.some(f => f.endsWith("/parapet.tmj")) || !files.some(f => f.endsWith("/basin.ldtk")))
                    throw new Error("Aqueduct archive lost the edited layer or import sources");
            }
            await block.locator(".try-reset").click();
            await runningAfterRestart(-1, 2);
            if ((await call("state")).state.canUndo) throw new Error("Aqueduct Reset retained authoring history");
        }
    }
}

async function downloadEditedProject() {
    await startTry("/ref/camera.CameraZone2D.html");
    const original = (await call("text")).text;
    const edited = await call("set", {component: "camera.CameraZone2D", field: "Zoom", value: 2.375});
    if (edited.error) throw new Error(edited.error);
    const snapshot = (await call("text")).text;
    if (!snapshot || snapshot === original) throw new Error("Current project fixture did not change its document");
    const entry = await page.locator(".try").first().getAttribute("data-example-entry");
    const [download] = await Promise.all([
        page.waitForEvent("download"),
        page.click(".try .try-edited-project"),
    ]);
    const file = await download.path();
    if (!file || !download.suggestedFilename().endsWith(".zip"))
        throw new Error("Expected a downloaded project ZIP");
    verifyEditedArchive(file, entry, snapshot);
    console.log("Current project download contains the edited Inspector document");
}

// Playwright exposes taps only. Use the browser's native touch protocol for drags.
async function touchSender(page) {
    if (page.context().browser().browserType().name() === "firefox") {
        const session = page._connection?.toImpl?.(page)?.delegate?._session;
        if (!session?.send) throw new Error("Firefox touch input requires the pinned local Playwright driver");
        return (type, point) => session.send("Page.dispatchTouchEvent", {type, touchPoints: [point], modifiers: 0});
    }
    const client = await page.context().newCDPSession(page);
    return (type, point) => client.send("Input.dispatchTouchEvent", {
        type, touchPoints: type === "touchEnd" || type === "touchCancel" ? [] : [point],
    });
}

// Touch input must travel through the actual canvas, including the Inspector's one-frame input fence.
async function mobileTry(browser, base, width, prefix, colorScheme) {
    const page = await browser.newPage({viewport: {width, height: 844}, isMobile: true, hasTouch: true, colorScheme, deviceScaleFactor: 2});
    let sendTouch;
    const errors = [];
    page.on("pageerror", error => errors.push(error.message));
    const component = "particles.ParticleSystem2D";
    const call = (method, args = {}) => page.evaluate(([m, payload]) => {
        const reply = JSON.parse(globalThis.aegoDocs.call(m, JSON.stringify(payload)));
        if (reply.error) throw new Error(reply.error);
        return reply;
    }, [method, args]);
    const viewport = async () => (await call("viewport")).viewport;
    const state = async () => (await call("state")).state;
    const field = async key => {
        const id = component + "." + key;
        return (await call("inspect", {component, fields: [id]})).inspection.observables[id];
    };
    async function expect(read, test, name) {
        const start = Date.now();
        for (;;) {
            const result = await read();
            if (test(result)) return result;
            if (Date.now() - start > 15000) throw new Error(name + " " + JSON.stringify(result));
            await sleep(60);
        }
    }
    async function drag(x, y, dx, dy, cancel = false) {
        for (let i = 0; i <= 7; i++) {
            const type = !i ? "touchStart" : i < 7 ? "touchMove" : cancel ? "touchCancel" : "touchEnd";
            const t = Math.min(i, 6)/6;
            await sendTouch(type, {x: Math.round(x + dx*t), y: Math.round(y + dy*t)});
            await sleep(35);
        }
    }
    try {
        sendTouch = await touchSender(page);
        await page.goto(base + prefix + "/ref/" + component + ".html");
        await page.locator(".try-start").tap();
        await page.waitForFunction(() => {
            if (document.querySelector(".try-status.error")) throw new Error(document.querySelector(".try-status").textContent);
            return document.querySelector(".try").dataset.state === "running";
        }, null, {timeout: 120000});
        const canvas = page.locator(".try canvas");
        const center = () => canvas.evaluate(c => window.scrollBy(0, c.getBoundingClientRect().y - 72));
        const pageY = () => page.evaluate(() => window.scrollY);
        await center();
        const start = await expect(viewport, v => v.scroll > 0 && v.scroll < v.scrollLimit, "initial card");
        const box = await canvas.boundingBox(), top = await pageY();
        const x = box.x + box.width * .65, y = box.y + (start.inspectorY + 183) * box.height/start.canvasHeight;
        const rate = await field("Rate");
        const wrong = await page.locator(".try").evaluate(b => {
            if (b.scrollWidth > b.clientWidth + 1) return "overflow";
            for (const control of b.querySelectorAll(".try-touch button, .try-experiment button, .try-experiment select, .try-bar button, .try-bar a")) {
                const r = control.getBoundingClientRect();
                if (r.width && (r.width < 43 || r.height < 43)) return control.outerHTML.slice(0, 120);
            }
        });
        if (wrong) throw new Error("mobile controls " + wrong);
        await drag(x, y, 1, -104);
        await expect(viewport, v => v.scroll > start.scroll + 80, "Inspector did not scroll");
        if (await pageY() !== top || await field("Rate") !== rate || (await state()).canUndo) throw new Error("swipe changed a property or scrolled the article");
        await drag(x, y - 104, 0, 104);
        await expect(viewport, v => Math.abs(v.scroll - start.scroll) < 3, "reverse swipe");
        await call("scrollInspector", {delta: start.scrollLimit - start.scroll - 24});
        await drag(x, y, 0, -100);
        await expect(viewport, v => Math.abs(v.scrollLimit - v.scroll) < 1, "Inspector edge");
        await expect(pageY, value => value > top + 60 && value < top + 90, "remaining swipe distance");
        await call("scrollInspector", {delta: start.scroll - start.scrollLimit});
        await center();
        await drag(box.x + 26, box.y + 26, 0, 0, true);
        await drag(x, box.y + 170, 1, -90);
        await expect(pageY, value => value > top + 70, "page trapped on canvas");
        if (Math.abs((await viewport()).scroll - start.scroll) > 3 || (await state()).canUndo) throw new Error("page scroll moved the Inspector");
        await center();
        const tapTool = i => page.touchscreen.tap(box.x + 28 + i*46, box.y + 24);
        await tapTool(0);
        await expect(state, s => s.paused, "pause");
        await tapTool(0);
        await expect(state, s => !s.paused, "resume");
        await drag(x, y, 58, 0);
        await expect(state, s => s.canUndo, "drag a number");
        await expect(() => field("Rate"), value => value !== rate, "emission unchanged");
        await tapTool(2);
        await expect(() => field("Rate"), value => value === rate, "undo");
        await tapTool(3);
        await expect(() => field("Rate"), value => value !== rate, "redo");
        await page.locator('.try-touch [data-key="X"]').tap();
        await expect(() => field("Particles.Emitting"), v => v === false, "stop emission");
        await expect(() => field("LiveParticles"), v => v === 0, "clear particles");
        await page.locator('.try-touch [data-key="R"]').tap();
        await expect(() => field("LiveParticles"), v => v > 0, "restart particles");
        const panel = page.locator(".try-experiment");
        await panel.locator('[data-filter="field"]').tap();
        const previous = await panel.locator("select").inputValue();
        await panel.locator('[data-step="1"]').tap();
        if (previous === await panel.locator("select").inputValue()) throw new Error("next experiment");
        await panel.locator('[data-step="-1"]').tap();
        await panel.locator(".try-run").tap();
        await panel.locator("output .try-reading .changed").first().waitFor({timeout: 60000});
        await page.locator(".try-bar .try-reset").tap();
        await expect(() => field("Rate"), v => v === rate, "reset");
        if (await panel.locator("output").textContent() || errors.length) throw new Error("reset or page error " + errors.join(", "));
        console.log(`try: ${prefix || "/en"} touch ${width}px ${colorScheme}, swipe, drag, history, game keys and experiment passed`);
    } finally {
        await page.close();
    }
}

async function stationProjects() {
    const viewport = page.viewportSize();
    try {
        for (const lang of ["", "/ru"]) {
            await page.setViewportSize(lang ? {width: 390, height: 830} : viewport);
            await startTry(lang + "/ref/gameui.UIRoot.html");
            const block = page.locator(".try").first();
            const data = await block.evaluate(b => ({
                scene: b.dataset.scene, entry: b.dataset.exampleEntry,
                manifest: new URL(b.dataset.exampleManifest, location.href).pathname,
                open: b.querySelector(".try-open").href,
                overflow: b.scrollWidth > b.clientWidth + 1,
            }));
            const link = new URL(data.open);
            const manifest = new URL(link.searchParams.get("manifest"));
            if (link.protocol !== "aego:" || link.hostname !== "example" || manifest.protocol !== "https:" ||
                manifest.pathname !== data.manifest || data.overflow)
                throw new Error("Signal Station launch or layout " + JSON.stringify({...data, scene: undefined}));
            await block.locator(".try-open").click();
            await block.locator(".try-status").filter({hasText: "project.aego"}).waitFor();
            const original = (await call("text")).text;
            const result = await call("set", {component: "gameui.UIRoot", field: "Scale", value: 1.125});
            const snapshot = (await call("text")).text;
            if (result.error || !snapshot || snapshot === original || !snapshot.includes("1.125"))
                throw new Error(result.error || "Station scale did not change");
            for (const [variant, selector, expected] of [
                ["original", ".try-project", data.scene], ["current", ".try-edited-project", snapshot],
                ["scene", ".try-download", snapshot],
            ]) {
                const [download] = await Promise.all([
                    page.waitForEvent("download"), block.locator(selector).click(),
                ]);
                const file = await download.path();
                if (variant === "scene") {
                    if (fs.readFileSync(file, "utf8") !== expected) throw new Error("Stale Station scene");
                    await block.locator(".try-status").filter({hasText: /without dependencies|без зависимостей/}).waitFor();
                    continue;
                }
                const names = verifyEditedArchive(file, data.entry, expected);
                for (const name of ["project.aego", "scripts/demo/main.aes", "assets/console.aeui", "assets/corners.png", "assets/radio.aeloc"])
                    if (!names.includes(name)) throw new Error("Station archive lost " + name);
                if (opts["station-out"]) {
                    const dir = path.join(opts["station-out"], lang ? "ru" : "en");
                    fs.mkdirSync(dir, {recursive: true});
                    await download.saveAs(path.join(dir, variant + ".zip"));
                }
            }
            await block.locator(".try-reset").click();
            await page.waitForFunction(text => JSON.parse(globalThis.aegoDocs.call("text", "{}")).text === text, original);
            console.log("Signal Station", lang || "/en", "launch, original, current, scene, Reset passed");
        }
    } finally {
        await page.setViewportSize(viewport);
    }
}

async function lifetimePause() {
    await startTry("/ru/ref/gameplay.Lifetime.html");
    const component = "gameplay.Lifetime";
    const field = component + ".Remaining";
    const remaining = async () => {
        const result = await call("inspect", {component, fields: [field]});
        if (result.error) throw Error(result.error);
        return result.inspection.observables[field];
    };
    async function toggle(want) {
        await page.keyboard.press("p");
        await page.waitForFunction(expected => {
            const s = JSON.parse(aegoDocs.call("state", "{}")).state;
            return s.running && s.paused === expected && !s.held;
        }, want, {timeout: 10000});
    }
    async function elapsedFrames(n) {
        const frame = await frameNow();
        await page.waitForFunction(goal => JSON.parse(aegoDocs.call("state", "{}")).state.frames >= goal,
            frame + n, {timeout: 10000});
    }
    for (const unscaled of [false, true]) {
        if (unscaled) {
            const previous = (await call("state")).state.restarts;
            const edited = await call("set", {component, field: "Unscaled", value: 1});
            if (edited.error) throw Error(edited.error);
            await runningAfterRestart(previous);
        }
        await clickTryCanvas();
        await toggle(true);
        const start = await remaining();
        await elapsedFrames(10);
        const paused = await remaining();
        if (unscaled ? paused >= start : paused !== start) throw Error("Lifetime used the wrong clock during pause");
        await toggle(false);
        await elapsedFrames(10);
        if (await remaining() >= paused) throw Error("Lifetime did not resume its countdown");
    }
    console.log("try: P pauses and resumes the game, Lifetime respects both clock domains");
}

async function manualPersist() {
    const id = "save.Persist";
    const xField = id + ".Node.X", enabledField = id + ".Node.Enabled";
    async function waitForLog(message) {
        await page.waitForFunction(want => {
            const reply = JSON.parse(aegoDocs.call("log", "{}"));
            for (const line of reply.log || []) if (line.error) throw Error(line.text);
            return reply.log?.some(line => line.text === want);
        }, message, { timeout: 15000 });
    }
    async function expectTarget(x, enabled) {
        await page.waitForFunction(({id, xField, enabledField, x, enabled}) => {
            const reply = JSON.parse(aegoDocs.call("inspect", JSON.stringify({component: id, fields: [xField, enabledField]})));
            const state = reply.inspection?.observables;
            return state?.[xField] === x && state?.[enabledField] === enabled;
        }, {id, xField, enabledField, x, enabled}, {timeout: 15000});
    }
    for (const prefix of ["", "/ru"]) {
        await startTry(prefix + "/ref/save.Persist.html");
        await waitForLog("game loaded");
        await clickTryCanvas();
        await expectTarget(2, true);
        await page.keyboard.press("Space");
        await expectTarget(-2, true);
        await page.keyboard.press("e");
        await expectTarget(-2, false);
        await page.keyboard.press("s");
        await waitForLog("game saved");
        for (let attempt = 0; attempt < 2; attempt++) {
            await page.keyboard.press("Space");
            await expectTarget(2, false);
            await page.keyboard.press("e");
            await expectTarget(2, true);
            await page.keyboard.press("l");
            await waitForLog("game loaded");
            await expectTarget(-2, false);
        }
        await page.click(".try .try-reset");
        await waitForLog("game loaded");
        await expectTarget(2, true);
        console.log("try:", prefix || "/en", "manual save, two keyboard loads and Reset passed");
    }
}

// Check the focused component's actual body, then retain the original guide's keyboard, input hint, Reset and golden-image checks.
async function motion() {
    await startTry("/ref/gameplay.Motion2D.html");
    const origin = (await call("pose", { node: "Runner" })).pose;
    if (!origin || origin.length !== 2) throw new Error("the Motion 2D component marker is missing");
    const previous = (await call("state")).state.restarts;
    const edited = await call("set", { component: "gameplay.Motion2D", field: "MaxSpeed", value: 6 });
    if (edited.error) throw new Error("motion component edit: " + edited.error);
    await runningAfterRestart(previous);
    await clickTryCanvas();
    await page.keyboard.down("d");
    try {
        await page.waitForFunction(x => JSON.parse(globalThis.aegoDocs.call("pose", JSON.stringify({node:"Runner"}))).pose?.[0] > x + 0.5,
            origin[0], {timeout: 30000});
    } finally {
        await page.keyboard.up("d");
    }
    const moved = (await call("pose", { node: "Runner" })).pose;
    if (!moved || moved[0] <= origin[0] + 0.5) throw new Error(`Motion 2D component did not move: ${JSON.stringify(origin)} -> ${JSON.stringify(moved)}`);
    const componentReset = await call("reset");
    if (componentReset.error) throw new Error("motion component reset: " + componentReset.error);
    await runningAfterRestart();
    const restored = (await call("pose", { node: "Runner" })).pose;
    if (!restored || restored.some((v, i) => Math.abs(v - origin[i]) > 0.02))
        throw new Error(`Motion 2D component did not reset: ${JSON.stringify(origin)} -> ${JSON.stringify(restored)}`);
    console.log("try: Motion2D component moved its body and reset");

    await startTry("/gameplay/motion.html");
    if (!(await page.locator(".try[data-input]").count())) fail("the Motion 2D try block does not ask for input");
    if (!(await page.locator(".try .try-input").count())) fail("the Motion 2D try scene shows no input hint");
    const from = (await call("pose", { node: "Player" })).pose;
    // The Inspector and game share one canvas. Clicking the Inspector focuses that canvas but must not dismiss the hint or route keys into the game.
    await clickTryInspector();
    if (!(await page.locator(".try .try-input").count())) fail("clicking the Inspector hid the game input hint");
    await page.keyboard.down("ArrowRight");
    const beforeInspectorKey = await frameNow();
    await page.waitForFunction((n) => JSON.parse(globalThis.aegoDocs.call("state", "{}")).state.frames >= n, beforeInspectorKey + 20, { timeout: 30000, polling: 16 });
    await page.keyboard.up("ArrowRight");
    const beforeGameFocus = (await call("pose", { node: "Player" })).pose;
    if (!from || !beforeGameFocus || Math.abs(beforeGameFocus[0] - from[0]) > 0.1)
        fail(`the Inspector click routed keyboard input into the game: ${JSON.stringify(from)} -> ${JSON.stringify(beforeGameFocus)}`);
    await clickTryCanvas();
    if (await page.locator(".try .try-input").count()) fail("the input hint stays after a click on the canvas");
    await page.keyboard.down("ArrowRight");
    const start = await frameNow();
    await page.waitForFunction((n) => JSON.parse(globalThis.aegoDocs.call("state", "{}")).state.frames >= n, start + 60, { timeout: 30000, polling: 16 });
    await page.keyboard.up("ArrowRight");
    const to = (await call("pose", { node: "Player" })).pose;
    if (!from || !to || !(to[0] > from[0] + 0.5)) fail(`the player did not move right: ${JSON.stringify(from)} -> ${JSON.stringify(to)}`);
    else console.log(`try: Motion2D moved from x ${from[0].toFixed(2)} to ${to[0].toFixed(2)}`);
    // Assert input on the live world, then reset and pause for the UI image so timing-dependent physics and camera follow cannot change its pose.
    const reset = await page.evaluate(() => {
        const invoke = (m, p = {}) => JSON.parse(globalThis.aegoDocs.call(m, JSON.stringify(p)));
        const loaded = invoke("reset");
        if (loaded.error) throw new Error("motion reset: " + loaded.error);
        const paused = invoke("play");
        if (paused.error) throw new Error("motion pause: " + paused.error);
        return { state: paused.state, pose: invoke("pose", { node: "Player" }).pose };
    });
    if (!reset.state?.paused || reset.state.frames !== 0 || reset.pose?.length !== 2 || reset.pose.some(v => Math.abs(v) > 1e-6)) {
        throw new Error("the motion image did not reset to its paused initial state: " + JSON.stringify(reset));
    }
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
    const still = (await call("state")).state;
    if (!still.paused || still.frames !== 0) throw new Error("the reset motion scene advanced before its image was captured");
    const canvas = page.locator(".try canvas");
    const geometry = await canvas.evaluate(c => {
        const r = c.getBoundingClientRect();
        return { x: r.x, y: r.y, width: r.width, height: r.height, drawingWidth: c.width, drawingHeight: c.height, DPR: devicePixelRatio };
    });
    console.log("try: paused initial image " + JSON.stringify({ pose: reset.pose, frames: still.frames, geometry }));
    const translate = await canvas.evaluate(c => {
        const old = c.style.translate;
        const r = c.getBoundingClientRect(), d = devicePixelRatio;
        c.style.translate = `${Math.round(r.x * d) / d - r.x}px ${Math.round(r.y * d) / d - r.y}px`;
        return old;
    });
    let shot;
    try {
        shot = await canvas.screenshot();
    } finally {
        await canvas.evaluate((c, old) => { c.style.translate = old; }, translate);
    }
    if (opts.shot) fs.writeFileSync(opts.shot, shot);
    await golden("try-motion2d", PNG.sync.read(shot));
}

// A real pointerdown and a key tap in the same browser task must reach the freshly focused game.
async function focusAndTap() {
    await startTry("/animation/player.html");
    const component = "animation.AnimationPlayer", field = `${component}.Speed`;
    const speed = async () => {
        const reply = await call("inspect", { component, fields: [field] });
        if (reply.error || !reply.inspection?.runtimeExecuting || typeof reply.inspection.observables?.[field] !== "number")
            throw new Error(`try Animation Player speed is unavailable: ${JSON.stringify(reply)}`);
        return reply.inspection.observables[field];
    };
    const before = await speed();
    if (before === 0) throw new Error("try Animation Player started with zero speed");
    const canvas = page.locator(".try canvas");
    await canvas.scrollIntoViewIfNeeded();
    const box = await canvas.boundingBox();
    const viewport = (await call("viewport")).viewport;
    if (!box || !viewport || viewport.width <= 50 || viewport.height <= 30)
        throw new Error("try Animation Player Game View is unavailable");
    await canvas.evaluate((element) => {
        globalThis.__aegoFocusProbe = null;
        element.addEventListener("pointerdown", (event) => {
            globalThis.__aegoFocusProbe = { trusted: event.isTrusted, primary: event.isPrimary, button: event.button };
            element.dispatchEvent(new KeyboardEvent("keydown", { bubbles: true, cancelable: true, code: "KeyB", key: "b" }));
            element.dispatchEvent(new KeyboardEvent("keyup", { bubbles: true, cancelable: true, code: "KeyB", key: "b" }));
        }, { once: true });
    });
    await canvas.click({ position: {
        x: (viewport.x + 50) * box.width / viewport.canvasWidth,
        y: (viewport.y + 30) * box.height / viewport.canvasHeight,
    } });
    const pointer = await page.evaluate(() => globalThis.__aegoFocusProbe);
    if (!pointer?.trusted || !pointer.primary || pointer.button !== 0)
        throw new Error(`try Animation Player pointer was not a trusted primary click: ${JSON.stringify(pointer)}`);
    await page.waitForFunction(({ component, field, expected }) => {
        const reply = JSON.parse(globalThis.aegoDocs.call("inspect", JSON.stringify({ component, fields: [field] })));
        return reply.inspection?.runtimeExecuting && reply.inspection.observables?.[field] === expected;
    }, { component, field, expected: -before }, { timeout: 15000, polling: 50 });
    console.log(`try: Animation Player first focused tap reversed speed ${before} -> ${await speed()}`);
}

// Send Inspector click, text, Backspace and Enter in one frame to check canvas event ordering.
async function inspectorQuickText() {
    await startTry("/ru/gameplay/health.html");
    const component = "gameplay.Health";
    const field = '.try .st-fields .v[data-k$="component:gameplay.Health/max"]';
    const expected = (value) => ({ [`${component}.Max`]: value, [`${component}.Current`]: value });
    const waitValue = async (value, previous, history) => {
        const h = await page.waitForFunction(({ field, component, value, previous, history }) => {
            const invoke = (method, payload = {}) => JSON.parse(globalThis.aegoDocs.call(method, JSON.stringify(payload)));
            const state = invoke("state").state;
            const inspection = invoke("inspect", { component, fields: [`${component}.Max`, `${component}.Current`] }).inspection;
            if (document.querySelector(field)?.textContent !== String(value) || !state?.running || state.paused ||
                state.restarts <= previous || !inspection?.runtimeExecuting ||
                inspection.observables?.[`${component}.Max`] !== value || inspection.observables?.[`${component}.Current`] !== value) return false;
            if (history === "undo" && !state.canRedo || history === "redo" && !state.canUndo) return false;
            if (history === "reset" && (state.canUndo || state.canRedo)) return false;
            return state;
        }, { field, component, value, previous, history }, { timeout: 30000, polling: 50 });
        const state = await h.jsonValue();
        await h.dispose();
        return state;
    };
    await inspect(component, expected(5));
    const canvas = page.locator(".try canvas");
    await canvas.scrollIntoViewIfNeeded();
    const box = await canvas.boundingBox();
    const viewport = (await call("viewport")).viewport;
    if (!box || !viewport || viewport.canvasWidth - viewport.x - viewport.width < 350 || viewport.canvasHeight < 500)
        throw new Error("try Health Inspector has an unexpected desktop layout");
    const point = (x, y) => ({ x: x * box.width / viewport.canvasWidth, y: y * box.height / viewport.canvasHeight });
    const scroll = point(viewport.x + viewport.width + 300, viewport.y + viewport.height * 0.7);
    const maxField = point(viewport.x + viewport.width + 270, 183);
    await page.mouse.move(box.x + scroll.x, box.y + scroll.y);
    for (let i = 0; i < 2; i++) {
        const before = await frameNow();
        await page.mouse.wheel(0, 400);
        await page.waitForFunction(n => JSON.parse(globalThis.aegoDocs.call("state", "{}")).state.frames >= n + 2,
            before, { timeout: 30000, polling: 16 });
    }
    const before = (await call("state")).state.restarts;
    await canvas.evaluate(element => {
        globalThis.__aegoInspectorProbe = null;
        element.addEventListener("pointerup", event => {
            globalThis.__aegoInspectorProbe = { trusted: event.isTrusted, primary: event.isPrimary, button: event.button };
            for (const [key, code] of [["9", "Digit9"], ["Backspace", "Backspace"], ["2", "Digit2"], ["Enter", "Enter"]])
                for (const type of ["keydown", "keyup"])
                    element.dispatchEvent(new KeyboardEvent(type, { bubbles: true, cancelable: true, key, code }));
        }, { once: true });
    });
    await canvas.click({ position: maxField });
    const pointer = await page.evaluate(() => globalThis.__aegoInspectorProbe);
    if (!pointer?.trusted || !pointer.primary || pointer.button !== 0)
        throw new Error(`try Inspector pointer was not a trusted primary click: ${JSON.stringify(pointer)}`);
    const edited = await waitValue(2, before, "redo");
    await canvas.click({ position: point(180, 15) }); // Отменить
    const undone = await waitValue(5, edited.restarts, "undo");
    await canvas.click({ position: point(260, 15) }); // Повторить
    await waitValue(2, undone.restarts, "redo");
    const reset = page.locator(".try .try-reset");
    await reset.evaluate(button => {
        globalThis.__aegoInspectorReset = null;
        button.addEventListener("click", event => {
            globalThis.__aegoInspectorReset = { trusted: event.isTrusted, state: JSON.parse(globalThis.aegoDocs.call("state", "{}")).state };
        }, { once: true });
    });
    await reset.click();
    const receipt = await page.evaluate(() => globalThis.__aegoInspectorReset);
    if (!receipt?.trusted || receipt.state?.frames !== 0 || receipt.state.canUndo || receipt.state.canRedo)
        throw new Error(`try Inspector Reset was not a fresh trusted reset: ${JSON.stringify(receipt)}`);
    await waitValue(5, -1, "reset");
    const waitFrames = async count => {
        const frame = await frameNow();
        await page.waitForFunction(n => JSON.parse(globalThis.aegoDocs.call("state", "{}")).state.frames >= n,
            frame + count, { timeout: 30000, polling: 50 });
    };
    const startPendingEdit = async value => {
        await canvas.click({ position: maxField });
        await waitFrames(3);
        await page.keyboard.type(String(value));
        await waitFrames(4);
    };
    // Reset must discard a focused, uncommitted edit, even if the canvas is later focused and Enter is pressed.
    await startPendingEdit(9);
    if ((await page.locator(field).textContent()) !== "5") throw new Error("try Inspector edit committed before Reset");
    await reset.click();
    await canvas.focus();
    await page.keyboard.press("Enter");
    await waitFrames(30);
    await waitValue(5, -1, "reset");

    // Repeat with the in-canvas Reset button, starting from a real committed edit so a missed toolbar click cannot pass as a successful reset.
    const beforeToolbarEdit = (await call("state")).state.restarts;
    await startPendingEdit(2);
    await page.keyboard.press("Enter");
    await waitValue(2, beforeToolbarEdit, "redo");
    await startPendingEdit(9);
    if ((await page.locator(field).textContent()) !== "2") throw new Error("try Inspector second edit committed early");
    await canvas.click({ position: point(100, 15) }); // Сбросить
    await waitValue(5, -1, "reset");
    await waitFrames(30);
    await waitValue(5, -1, "reset");
    const errors = (await call("log")).log?.filter(line => line.error) || [];
    if (errors.length) throw new Error(`try Inspector runtime errors: ${JSON.stringify(errors)}`);
    console.log("try: ordered Inspector text, Undo, Redo and both dirty-field Resets work");
}

// Exercise the published guide's albedo/normal/material bundle and moving-light script; static HTML cannot prove the docs WASM runtime can mount and play it.
async function normalMapping(url = "/render2d/normal-mapping.html") {
    await startTry(url);
    const bundle = await page.locator(".try").getAttribute("data-artifacts");
    if (!bundle || Buffer.from(bundle, "base64").subarray(0, 4).toString() !== "AETB")
        throw new Error("the normal-mapping guide did not supply its prepared asset bundle");
    const from = (await call("pose", { node: "Moving light" })).pose;
    if (!from || from.length !== 2) throw new Error("the guide's moving light is missing");
    await page.waitForFunction(([x, y]) => {
        const r = JSON.parse(globalThis.aegoDocs.call("pose", JSON.stringify({ node: "Moving light" })));
        return r.pose && Math.hypot(r.pose[0] - x, r.pose[1] - y) > 0.25;
    }, from, { timeout: 15000 });
    const edit = await call("set", { component: "engine.Light2D", field: "height", value: 3.25 });
    if (edit.error) throw new Error("edit light height: " + edit.error);
    // The document publishes its new text and the restarted world on Tick.
    await page.waitForFunction(() => {
        const c = document.querySelector('.try .st-fields .v[data-k$="component:engine.Light2D/height"]');
        return c?.textContent === "3.25" && c.classList.contains("changed");
    }, null, { timeout: 15000 });
    console.log("try: prepared normal-mapping example mounted, light moved, height edit applied");
}

// Exercise edits, restarts and the scripted material pulse in both language versions, not just the presence of a Try it block.
async function lightingAndMaterials() {
    const cases = [
        { name: "Light2D", node: "Warm point light", field: "height", value: 3.25, text: "3.25" },
        { name: "LightOccluder2D", node: "Manual occluder", field: "closed", value: 0, text: "false" },
        { name: "LightingEnvironment2D", node: "Lighting environment", field: "ambientIntensity", value: 0.37, text: "0.37" },
        { name: "MaterialOverride", node: "Flash instance", animated: true },
        { name: "Mesh2D", node: "Mesh 2D", field: "order", value: 0, text: "0", initial: "2", visualOrder: true },
        { name: "SpriteRenderer", node: "Sprite", field: "order", value: -1, text: "-1", initial: "1", visualOrder: true },
    ];
    for (const prefix of ["", "/ru"]) {
        for (const example of cases) {
            if (opts["mesh-only"] === "true" && example.name !== "Mesh2D") continue;
            if (opts["components-only"] === "true" && !example.visualOrder) continue;
            const component = `engine.${example.name}`;
            await startTry(`${prefix}/ref/${component}.html`);
            if (await page.locator(".try").first().getAttribute("data-select") !== component)
                throw new Error(`try ${component}: incorrect component selection`);
            const pose = await call("pose", { node: example.node });
            if (!pose.pose || pose.pose.length !== 2) throw new Error(`try ${component}: missing ${example.node}`);
            if (example.animated) {
                const fields = (value, explicit) => ({
                    "engine.MaterialOverride.FlashValue": value,
                    "engine.MaterialOverride.FlashExplicit": explicit,
                    "engine.MaterialOverride.ReferenceFlash": 0,
                });
                await inspect(component, fields(0, false));
                const previous = (await call("state")).state.restarts;
                const toggle = await call("scriptEnabled", { script: "game.demo.SetFlash", enabled: true });
                if (toggle.error) throw new Error("try MaterialOverride action: " + toggle.error);
                await runningAfterRestart(previous);
                await inspect(component, fields(1, true));
                const reset = await call("reset");
                if (reset.error) throw new Error("try MaterialOverride reset: " + reset.error);
                await runningAfterRestart();
                await inspect(component, fields(0, false));
                // Test the scripted pulse on the materials guide as well.
                await startTry(`${prefix}/render2d/materials.html`);
                const guidePose = await call("pose", { node: example.node });
                if (!guidePose.pose || guidePose.pose.length !== 2) throw new Error("material guide is missing the pulse instance");
            }
            const gameImage = async () => {
                await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
                const shot = PNG.sync.read(await page.locator(".try canvas").screenshot());
                const width = Math.floor(shot.width / 2), height = shot.height - 30;
                const data = Buffer.alloc(width * height * 4);
                for (let y = 0; y < height; y++)
                    shot.data.copy(data, y * width * 4, ((y + 30) * shot.width) * 4, ((y + 30) * shot.width + width) * 4);
                return { width, height, data };
            };
            const beforeOrder = example.visualOrder ? await gameImage() : null;
            if (example.field) {
                const previous = (await call("state")).state.restarts;
                const result = await call("set", { component, field: example.field, value: example.value });
                if (result.error) throw new Error(`try ${component}: ${result.error}`);
                const selector = `.try .st-fields .v[data-k$="component:${component}/${example.field}"]`;
                await page.waitForFunction(([sel, text, restarts, live]) => {
                    const cell = document.querySelector(sel);
                    const state = JSON.parse(globalThis.aegoDocs.call("state", "{}")).state;
                    return cell?.textContent?.trim() === text && cell.classList.contains("changed") && (live ? state?.restarts === restarts : state?.restarts > restarts);
                }, [selector, example.text, previous, !!example.visualOrder], { timeout: 20000, polling: 100 });
            }
            if (example.visualOrder) {
                const edited = await gameImage();
                if (edited.width !== beforeOrder.width || edited.height !== beforeOrder.height ||
                    pixelmatch(beforeOrder.data, edited.data, null, edited.width, edited.height, { threshold: 0.05 }) < 100)
                    throw new Error(`try ${component}: changing order did not visibly affect the Game View`);
                const reset = await call("reset");
                if (reset.error) throw new Error(`try ${component} reset: ` + reset.error);
                await page.waitForFunction(([sel, value]) => {
                    const cell = document.querySelector(sel);
                    return cell?.textContent?.trim() === value && !cell.classList.contains("changed");
                }, [`.try .st-fields .v[data-k$="component:${component}/${example.field}"]`, example.initial], { timeout: 20000 });
                const restored = await gameImage();
                if (restored.width !== beforeOrder.width || restored.height !== beforeOrder.height ||
                    pixelmatch(beforeOrder.data, restored.data, null, restored.width, restored.height, { threshold: 0.05 }) > 99)
                    throw new Error(`try ${component}: Reset did not restore the Game View`);
            }
            if (example.animated) {
                const reset = await page.evaluate(() => {
                    const invoke = (m) => JSON.parse(globalThis.aegoDocs.call(m, "{}"));
                    const loaded = invoke("reset");
                    if (loaded.error) throw new Error(loaded.error);
                    return invoke("play");
                });
                if (reset.error || !reset.state?.paused || reset.state.frames !== 0)
                    throw new Error("try MaterialOverride: could not pause the reset scene");
                // A frame number is not an animation time: under different render pacing, frames 12 and 50 can show the same phase.
                const sample = async (relation, threshold) => {
                    const resumed = await call("play");
                    if (resumed.error || !resumed.state?.running || resumed.state.paused)
                        throw new Error("try MaterialOverride: could not resume the pulse");
                    const handle = await page.waitForFunction(pauseAtMaterialFlash, { relation, threshold }, { timeout: 30000, polling: 16 });
                    const observed = await handle.jsonValue();
                    await handle.dispose();
                    await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))));
                    const image = PNG.sync.read(await page.locator(".try canvas").screenshot());
                    const held = await call("state");
                    const inspection = await call("inspect", { component, fields: ["engine.MaterialOverride.FlashValue"] });
                    if (held.error || !held.state?.paused || held.state.frames !== observed.frames ||
                        held.state.restarts !== observed.restarts || inspection.error ||
                        inspection.inspection?.observables?.["engine.MaterialOverride.FlashValue"] !== observed.value)
                        throw new Error("try MaterialOverride: pulse did not stay paused for its image");
                    return { image, observed };
                };
                const low = await sample("atMost", 0.25), high = await sample("atLeast", 0.75);
                if (high.observed.frames <= low.observed.frames || high.observed.restarts !== low.observed.restarts)
                    throw new Error(`try MaterialOverride: pulse did not advance: ${JSON.stringify({ low: low.observed, high: high.observed })}`);
                const before = low.image, after = high.image;
                if (before.width !== after.width || before.height !== after.height)
                    throw new Error("try MaterialOverride: scene dimensions changed between samples");
                // Compare the left-hand scene, excluding the changing Inspector/toolbar UI; subtle linear-to-display changes can fall below the golden's 0.1 threshold.
                const width = Math.floor(before.width * 0.4), height = before.height;
                const crop = (image) => {
                    const data = Buffer.alloc(width * height * 4);
                    for (let y = 0; y < height; y++)
                        image.data.copy(data, y * width * 4, y * image.width * 4, (y * image.width + width) * 4);
                    return data;
                };
                const changed = pixelmatch(crop(before), crop(after), null, width, height, { threshold: 0.01 });
                if (changed < 100)
                    throw new Error(`try MaterialOverride: the scripted pulse did not visibly change the scene: ${changed} pixels, ${JSON.stringify({ low: low.observed, high: high.observed })}`);
                console.log(`try: ${prefix || "/en"} MaterialOverride pulse ${low.observed.value.toFixed(3)} -> ${high.observed.value.toFixed(3)}, ${changed} changed pixels`);
            }
            console.log(`try: ${prefix || "/en"} ${component} runs${example.field ? " and edits" : " with animation"}`);
        }
    }
}

async function noiseGuides() {
    for (const prefix of ["", "/ru"]) {
        for (const guide of ["field", "chunks", "biomes"]) {
            const url = prefix + "/noise/" + guide + ".html";
            await startTry(url);
            const restored = await call("reset");
            if (restored.error) throw new Error(url + ": " + restored.error);
            await runningAfterRestart(-1, 10);
            const messages = (await call("log")).log || [];
            if (messages.some(line => line.error)) throw new Error(url + ": " + JSON.stringify(messages));
            const viewport = (await call("viewport")).viewport;
            const canvas = page.locator(".try canvas");
            await canvas.scrollIntoViewIfNeeded();
            const box = await canvas.boundingBox();
            if (!box || !viewport?.width) throw new Error(url + ": missing Game View");
            const sx = box.width / viewport.canvasWidth, sy = box.height / viewport.canvasHeight;
            const screenshot = async () => PNG.sync.read(await page.screenshot({clip: {
                x: box.x + viewport.x*sx, y: box.y + viewport.y*sy, width: viewport.width*sx, height: viewport.height*sy,
            }}));
            const img = await screenshot();
            if (guide === "field") {
                const original = await page.locator(".try[data-scene]").evaluate(block => ({
                    scene: block.dataset.scene, select: block.dataset.select, code: block.dataset.code, artifacts: block.dataset.artifacts,
                }));
                for (const settings of ["UseProfile=true", "FBM=true", "Volume=true FBM=true Gain=0.75 Lacunarity=1.5 Octaves=3 UnitRange=true"]) {
                    const scene = original.scene.replace("Profile=asset(", settings + " Profile=asset(");
                    const loaded = await call("load", {...original, scene});
                    if (loaded.error) throw new Error(url + ": " + loaded.error);
                    await runningAfterRestart(-1, 10);
                    const log = (await call("log")).log || [];
                    if (log.some(line => line.error)) throw new Error(url + ": " + JSON.stringify(log));
                    const edited = await screenshot();
                    const changed = pixelmatch(img.data, edited.data, null, img.width, img.height, {threshold: 0.05});
                    if (changed < 100) throw new Error(url + ": no visible change for " + settings);
                }
            }
            const colors = new Map();
            for (let offset=0; offset<img.data.length; offset+=4) {
                const color=img.data.readUInt32BE(offset);
                colors.set(color,(colors.get(color)||0)+1);
            }
            if (img.width*img.height - Math.max(...colors.values()) < 100) throw new Error(url + ": blank field");
            console.log("noise guide " + url + " loaded, reset and rendered");
        }
    }
}

const srv = await serve(site);
const base = `http://127.0.0.1:${srv.address().port}`;
const browser = opts.browser === "firefox" ? await firefox.launch({
    headless: process.env.AEGO_TRY_FIREFOX_HEADED !== "1",
    executablePath: process.env.FIREFOX || undefined,
    firefoxUserPrefs: {"webgl.force-enabled": true, "webgl.disabled": false},
}) : await chromium.launch({
    executablePath,
    headless: true,
    args: ["--mute-audio", "--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"],
});
const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 1, colorScheme: "dark" });
if (opts.traffic === "true" || measureOnly) await installTrafficProbe(page);
page.on("pageerror", (e) => fail("page error: " + e.message));
const call = (m, p = {}) => page.evaluate(([m, p]) => JSON.parse(globalThis.aegoDocs.call(m, JSON.stringify(p))), [m, p]);
const cell = '.try .st-fields .v[data-k$="component:physics.BoxCollider2D/restitution"]';
const restitution = () => page.locator(cell).first().textContent();

try {
    if (opts["touch-only"] === "true") {
        await mobileTry(browser, base, 320, "", "light");
        await mobileTry(browser, base, 390, "/ru", "dark");
    } else if (opts["experiment-only"] === "true") {
        await guidedMovement();
    } else if (opts["events-only"] === "true") {
        await healthEventLog();
    } else if (opts["aqueduct-only"] === "true") {
        await aqueductAuthoring();
    } else if (opts["camera-zone-only"] === "true") {
        await cameraZoneTravel();
    } else if (opts["try-retry-only"] === "true") {
        await retryFailedBoot();
        await retryFailedBoot();
    } else if (opts["station-only"] === "true") {
        await stationProjects();
    } else if (opts["project-download-only"] === "true") {
        await downloadEditedProject();
    } else if (opts["noise-only"] === "true") {
        await noiseGuides();
    } else if (opts["lifetime-only"] === "true") {
        await lifetimePause();
    } else if (opts["persist-only"] === "true") {
        await manualPersist();
    } else if (opts["audio-only"] === "true") {
        await sound();
    } else if (opts["mesh-only"] === "true" || opts["components-only"] === "true") {
        await lightingAndMaterials();
    } else {
    let docsFetches = 0;
    page.on("request", (r) => {
        if (r.url().includes("/try/aego-docs.wasm")) docsFetches++;
    });
    await page.goto(base + "/ref/physics.Body2D.html");
    const shared = await page.evaluate(async () => {
        const play = await globalThis.aegoRuntime("play", "aego.wasm", "aegoReady", "aego");
        const code = 'package demo\n\nimport "aego/log"\n\nscript S {\n\tfunc Ready() {\n\t\tlog.Info("shared")\n\t}\n}\n';
        return JSON.parse(play.call("run", JSON.stringify({ files: { "main.aes": code }, frames: 5 })));
    });
    if (shared.error || !(shared.log || []).some((l) => l.text.includes("shared"))) fail("the playground runtime did not run a snippet: " + JSON.stringify(shared));
    const started = Date.now();
    await page.click(".try .try-start");
    await page.waitForFunction(
        () => {
            const s = document.querySelector(".try .try-status");
            if (s && s.classList.contains("error")) throw new Error(s.textContent);
            if (!globalThis.aegoDocs || !globalThis.aegoDocs.call) return false;
            const r = JSON.parse(globalThis.aegoDocs.call("state", "{}"));
            return r.state && r.state.frames >= 30;
        },
        null,
        { timeout: 120000, polling: 100 },
    );
    console.log(`try: running after ${Date.now() - started} ms, next to the playground runtime`);
    if (measureOnly) {
        const traffic = await measureTrafficFrames(page, "try", ".try canvas", +(opts.warmup ?? 120), +(opts.frames ?? 120));
        const report = { mode: "measurement-only; functional gates not run", profile: "try", scene: "physics.Body2D", viewport: [1280, 900], DPR: 1, browserVersion: browser.version(), traffic };
        console.log("measurement " + JSON.stringify(report));
        if (opts.report) fs.writeFileSync(opts.report, JSON.stringify(report, null, 2) + "\n");
    } else {
    if (opts.traffic === "true") {
        const first = await page.evaluate(() => ({ frames: JSON.parse(globalThis.aegoDocs.call("state", "{}")).state.frames, traffic: globalThis.__aegoTraffic.begin(".try canvas") }));
        await sleep(3000);
        const last = await page.evaluate(() => ({ frames: JSON.parse(globalThis.aegoDocs.call("state", "{}")).state.frames, traffic: globalThis.__aegoTraffic.end() }));
        const report = { profile: "try", scene: "physics.Body2D", viewport: [1280, 900], DPR: 1, traffic: summarizeTraffic(first.traffic, last.traffic, last.frames - first.frames) };
        console.log("try traffic " + JSON.stringify(report));
        if (opts.report) {
            fs.mkdirSync(path.dirname(path.resolve(opts.report)), { recursive: true });
            fs.writeFileSync(opts.report, JSON.stringify(report, null, 2) + "\n");
        }
    }
    const set = await call("set", { component: "physics.BoxCollider2D", field: "restitution", value: 0.75 });
    if (set.error) throw new Error("set: " + set.error);
    await page.waitForFunction((sel) => {
        const c = document.querySelector(sel);
        return c && c.textContent === "0.75" && c.classList.contains("changed");
    }, cell, { timeout: 10000 });
    const st = (await call("state")).state;
    if (st.restarts < 1 || !st.running) fail(`the edit did not restart the scene: ${JSON.stringify(st)}`);
    await page.click(".try .try-reset");
    await page.waitForFunction((sel) => !document.querySelector(sel).classList.contains("changed"), cell, { timeout: 10000 }).catch(() => {});
    if ((await restitution()) === "0.75") fail("Reset kept the edit");
    const again = await page.evaluate(async () => {
        const a = await globalThis.aegoRuntime("try", "aego-docs.wasm", "aegoDocsReady", "aegoDocs");
        const b = await globalThis.aegoRuntime("play", "aego.wasm", "aegoReady", "aego");
        return a === globalThis.aegoDocs && JSON.parse(b.call("run", JSON.stringify({ files: { "main.aes": "package demo\n" }, frames: 1 }))).frames >= 1;
    });
    if (!again) fail("a second request did not reuse the runtimes");
    if (docsFetches !== 1) fail(`aego-docs.wasm was fetched ${docsFetches} times`);
    else console.log("try: edit, restart, reset and runtime reuse work");
    await sound();
    await manualPersist();
    await retryFailedBoot();
    await downloadEditedProject();
    if (browser.browserType() === chromium) {
        await mobileTry(browser, base, 320, "", "light");
        await mobileTry(browser, base, 390, "/ru", "dark");
    }
    await stationProjects();
    await aqueductAuthoring();
    await guidedMovement();
    await healthEventLog();
    await cameraZoneTravel();
    await lifetimePause();
    await noiseGuides();
    await motion();
    await focusAndTap();
    await inspectorQuickText();
    await normalMapping();
    await normalMapping("/ru/render2d/normal-mapping.html");
    await lightingAndMaterials();
    }
    }
} catch (e) {
    const status = await page.locator(".try-status").first().textContent({timeout: 2000}).catch(() => "");
    const state = await call("state").catch(() => null);
    fail(`${page.url()} ${e.message} ${status} ${JSON.stringify(state?.state ?? {})}`);
} finally {
    await browser.close();
    srv.close();
}
if (failures.length) {
    console.error(`${failures.length} failure(s)`);
    process.exit(1);
}
console.log(opts["lifetime-only"] === "true" ? "web try Lifetime: ok" : opts["persist-only"] === "true" ? "web try persistence: ok" : opts["audio-only"] === "true" ? "web try audio: ok" : opts["mesh-only"] === "true" ? "web try Mesh2D only: ok; other scenarios not run" : opts["components-only"] === "true" ? "web try Mesh2D and SpriteRenderer only: ok; other scenarios not run" : measureOnly ? "web try measurement complete; functional gates not run" : "web try: ok");
