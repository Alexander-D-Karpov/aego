// Signal Station in a static web export. All actions pass through the canvas.
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { PNG } from "pngjs";

const { chromium, firefox } = await import(process.env.PLAYWRIGHT_MODULE ?? "playwright-core");
const root = fs.realpathSync(process.argv[2]);
const results = path.resolve(process.argv[3]);
fs.mkdirSync(results, { recursive: true });
const mime = { ".html": "text/html", ".js": "text/javascript", ".wasm": "application/wasm", ".json": "application/json" };
const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://localhost");
    const name = url.pathname === "/" ? "/index.html" : url.pathname;
    const file = path.resolve(root, "." + name);
    if (!file.startsWith(root + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile() ||
        !fs.realpathSync(file).startsWith(root + path.sep)) {
        res.writeHead(404).end();
        return;
    }
    res.writeHead(200, { "Content-Type": mime[path.extname(file)] ?? "application/octet-stream", "Content-Length": fs.statSync(file).size });
    fs.createReadStream(file).pipe(res);
});

async function advance(page, frames = 4) {
    const before = await page.evaluate(() => aegoGame.frames());
    await page.waitForFunction(n => aegoGame.frames() >= n, before + frames, { timeout: 20000 });
}

function count(image, x, y, w, h, test) {
    let n = 0;
    for (let j = y; j < y + h; j++) {
        for (let i = x; i < x + w; i++) {
            const k = 4 * (j * image.width + i);
            if (test(image.data[k], image.data[k+1], image.data[k+2])) n++;
        }
    }
    return n;
}
const teal = (r,g,b) => g > 145 && g-r > 50 && b > 110;
const gold = (r,g,b) => r > 160 && r-b > 70;
const white = (r,g,b) => Math.min(r,g,b) > 170;

async function editName(page) {
    await page.mouse.click(380,272);
    const el = page.locator("textarea[data-aego-input]");
    await el.waitFor({state:"attached"});
    const x = async () => {
        await advance(page,2);
        return el.evaluate(t => {
            if (document.activeElement !== t) throw new Error("lost IME focus");
            return t.getBoundingClientRect().left;
        });
    };
    const compose = async (str,submit) => {
        await el.evaluate((t,[data,ok]) => {
            const send = (type,data) => t.dispatchEvent(new CompositionEvent(type,{data,bubbles:true}));
            send("compositionstart","");
            send("compositionupdate",data);
            t.dispatchEvent(new KeyboardEvent("keydown",{code:"Enter",key:"Enter",isComposing:true,bubbles:true}));
            send("compositionend",ok?data:"");
            if (ok) t.dispatchEvent(new InputEvent("input",{inputType:"insertFromComposition",data,bubbles:true}));
        },[str,submit]);
    };
    const a = await x();
    assert.ok(a>240 && a<360, "candidate outside input "+a);
    await compose("文",false);
    assert.equal(await x(),a,"cancelled composition");
    await compose("X",true);
    const b = await x();
    assert.ok(b>a,"commit did not move caret");
    await compose("X",true);
    const c = await x();
    assert.ok(Math.abs((c-b)-(b-a))<2,"repeated composition");
    await page.keyboard.press("Control+z");
    assert.equal(await x(),b,"composition committed twice");
    await page.keyboard.press("x");
    const before = await x();
    assert.ok(before>b,"beforeinput");
    await el.evaluate(t => {
        const d = new DataTransfer();
        d.setData("text/plain","И".repeat(15)+"A駅"+"語".repeat(5000));
        const paste = new ClipboardEvent("paste",{clipboardData:d,bubbles:true,cancelable:true});
        // Firefox constructs an empty clipboard for synthetic paste events.
        if (paste.clipboardData !== d) Object.defineProperty(paste,"clipboardData",{value:d});
        t.dispatchEvent(paste);
    });
    assert.ok(await x()>before+50,"paste");
    await page.keyboard.press("Control+z");
    assert.equal(await x(),before,"paste split across history");
    await page.keyboard.insertText("e\u0301");
    await advance(page,2);
    await page.keyboard.press("Backspace");
    assert.equal(await x(),before,"grapheme split");
    await page.keyboard.press("Enter");
    await el.waitFor({state:"detached"});
    await advance(page,2);
}

async function run(browser, name, fallback) {
    const id = name + (fallback ? "-canvas" : "-webgl");
    const errors = [];
    const page = await browser.newPage({ viewport: { width: 960, height: 540 }, hasTouch: true });
    page.on("pageerror", e => errors.push(e.message));
    const capture = async label => {
        await advance(page);
        return PNG.sync.read(await page.screenshot({ path: path.join(results, id + "-" + label + ".png") }));
    };
    if (fallback) await page.addInitScript(() => {
        const original = HTMLCanvasElement.prototype.getContext;
        HTMLCanvasElement.prototype.getContext = function (kind, ...args) {
            return kind === "webgl2" ? null : original.call(this, kind, ...args);
        };
    });
    await page.goto("http://127.0.0.1:" + server.address().port + "/");
    await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 10, null, { timeout: 60000 });
    const canvas = page.locator("canvas[data-aego]").first();
    const info = await canvas.evaluate(c => ({
        userAgent: navigator.userAgent, dpr: devicePixelRatio, visibility: document.visibilityState,
        viewport: [innerWidth,innerHeight], backing: [c.width,c.height], maxTouchPoints: navigator.maxTouchPoints,
        renderer: c.getContext("webgl2") ? "webgl2" : c.getContext("2d") ? "canvas" : "unknown"
    }));
    assert.equal(info.renderer, fallback ? "canvas" : "webgl2");
    assert.equal(info.visibility, "visible");
    const before = await capture("before");
    const ink = count(before,395,130,170,96,gold);
    assert.ok(ink > 120, "Arabic greeting missing");
    assert.ok(count(before,375,236,40,68,teal)>200, "initial marker");
    await page.mouse.click(582,355);
    assert.ok(count(await capture("right"),543,236,40,68,teal)>200, "pointer did not move the marker");
    await canvas.focus();
    await page.keyboard.press("ArrowLeft");
    await advance(page);
    await page.keyboard.press("Enter");
    assert.ok(count(await capture("left"),375,236,40,68,teal)>200, "keyboard did not move the marker");
    if (!fallback) {
        const restored = await canvas.evaluate(c => {
            const extension = c.getContext("webgl2").getExtension("WEBGL_lose_context");
            if (!extension) return false;
            return new Promise(resolve => {
                c.addEventListener("webglcontextlost", event => {
                    event.preventDefault();
                    requestAnimationFrame(() => extension.restoreContext());
                }, { once: true });
                c.addEventListener("webglcontextrestored", () => resolve(true), { once: true });
                setTimeout(() => resolve(false), 8000);
                extension.loseContext();
            });
        });
        assert.ok(restored, "context restoration");
        assert.equal(count(await capture("restored"),395,130,170,96,gold),ink,"atlas after restoration");
    }
    await page.touchscreen.tap(480,435);
    const neutral = async () => { await advance(page); await page.mouse.move(753,266); };
    await neutral();
    const menu = await capture("menu");
    assert.ok(count(menu,410,50,140,54,white)>120, "menu title");
    const checked = count(menu,498,116,55,52,teal);
    assert.ok(checked>15, "initial check mark");
    await page.touchscreen.tap(371,142);
    const options = await capture("options");
    assert.ok(count(options,300,225,100,35,white)>count(menu,300,225,100,35,white), "dropdown missing");
    await page.touchscreen.tap(582,142);
    await neutral();
    assert.equal(count(await capture("outside"),498,116,55,52,teal),checked,"dropdown click leaked");
    await page.touchscreen.tap(582,142);
    await neutral();
    assert.equal(count(await capture("unchecked"),498,116,55,52,teal),0, "toggle");
    await page.touchscreen.tap(340,378);
    await advance(page);
    await page.touchscreen.tap(480,378);
    const after = await capture("transfer");
    assert.ok(count(after,293,355,94,44,white)>count(menu,293,355,94,44,white), "source slot not emptied");
    assert.ok(count(after,430,355,100,44,white)<count(menu,430,355,100,44,white), "destination not filled");
    await editName(page);
    await page.touchscreen.tap(480,457);
    assert.ok(count(await capture("closed"),375,236,40,68,teal)>200, "return from settings");
    if (!fallback) {
        const press = async key => { await page.keyboard.press(key); await advance(page, 2); };
        const saved = () => page.evaluate(() => Object.keys(localStorage).filter(k => k.endsWith("/profiles/default/settings.aetext")));
        await canvas.focus();
        await press("F10");
        const profile = await capture("profile");
        assert.ok(count(profile, 27, 420, 52, 74, teal) > 10, "profile must show the enabled camera effect");
        await press("Tab");
        await press("Enter");
        for (let i = 0; i < 4; ++i) await press("Tab");
        await page.evaluate(() => {
            const original = Storage.prototype.setItem;
            Storage.prototype.setItem = function (k, value) {
                if (k.endsWith("/settings.aetext")) {
                    Storage.prototype.setItem = original;
                    throw new DOMException("Quota exhausted", "QuotaExceededError");
                }
                return original.call(this, k, value);
            };
        });
        await press("Enter");
        await capture("quota");
        assert.deepEqual(await saved(), [], "failed write changed the profile");
        await press("Enter");
        assert.equal((await saved()).length, 1, "retry the retained draft");
        await press("F10");
        await page.reload();
        await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 10, null, { timeout: 60000 });
        await canvas.focus();
        await press("F10");
        assert.equal(count(await capture("reopened"), 27, 420, 52, 74, teal), 0, "profile preference didn't survive restart");
        await press("F10");
    }
    for (const [width,height] of [[360,800],[800,360]]) {
        await page.setViewportSize({width,height});
        const frame = await capture(String(width));
        assert.ok(count(frame,width/2-120,height/2-100,240,85,gold)>60, "resized greeting");
    }
    assert.deepEqual(errors,[]);
    console.log(JSON.stringify({ id, version: browser.version(), ...info, ink, checked, touch:"Playwright" }));
    await page.close();
}

await new Promise(resolve => server.listen(0,"127.0.0.1",resolve));
try {
    for (const name of ["chromium","firefox"]) {
        const browser = name === "firefox" ?
            await firefox.launch({firefoxUserPrefs:{"media.volume_scale":"0.0","webgl.force-enabled":true}}) :
            await chromium.launch({executablePath:process.env.CHROMIUM || "/usr/bin/chromium",args:["--mute-audio","--enable-unsafe-swiftshader","--use-angle=swiftshader"]});
        try {
            for (const fallback of [false,true]) await run(browser,name,fallback);
        } finally { await browser.close(); }
    }
} finally { server.close(); }
