import assert from "node:assert/strict";

async function visible(page) {
    const colors = await page.locator("canvas[data-aego]").first().evaluate(canvas => {
        const ctx = canvas.getContext("2d");
        if (!ctx || canvas.dataset.aegoRenderer !== "canvas2d") return 0;
        const sample = document.createElement("canvas");
        sample.width = 160;
        sample.height = 90;
        const preview = sample.getContext("2d");
        preview.drawImage(canvas, 0, 0, sample.width, sample.height);
        return new Set(new Uint32Array(preview.getImageData(0, 0, sample.width, sample.height).data.buffer)).size;
    });
    assert(colors > 12, "Canvas 2D did not present a visible scene");
}

export async function canvasFallback(browser, base) {
    const page = await browser.newPage({ viewport: { width: 960, height: 540 } });
    const errors = [];
    page.on("pageerror", e => errors.push(e.message));
    try {
        await page.addInitScript(() => {
            const create = HTMLCanvasElement.prototype.getContext;
            HTMLCanvasElement.prototype.getContext = function (kind, ...args) {
                if (location.search === "?denyCanvas" && this.hasAttribute("data-aego")) return null;
                if (kind === "webgl2") {
                    if (location.pathname.includes("/ref/")) throw new DOMException("GPU blocked", "SecurityError");
                    return null;
                }
                return create.call(this, kind, ...args);
            };
        });
        await page.goto(base + "/demo/");
        await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 10, null, {timeout: 60000});
        await visible(page);
        await page.locator("canvas[data-aego]").focus();
        await page.keyboard.down("Escape");
        await page.waitForFunction(() => globalThis.aegoGame.menuOpen());
        await page.keyboard.up("Escape");
        const released = await page.evaluate(() => globalThis.aegoGame.frames());
        await page.waitForFunction(n => globalThis.aegoGame.frames() > n + 1, released);
        await page.keyboard.down("Escape");
        await page.waitForFunction(() => !globalThis.aegoGame.menuOpen());
        await page.keyboard.up("Escape");
        await page.goto(base + "/ref/gameplay.Motion2D.html");
        await page.locator(".try-start").first().click();
        await page.waitForSelector('.try[data-state="running"]', {timeout: 60000});
        await visible(page);
        await page.locator(".try-reset").first().click();
        await page.waitForFunction(() => JSON.parse(globalThis.aegoDocs.call("state","{}")).state.frames >= 3);
        await visible(page);
        await page.goto(base + "/demo/?denyCanvas");
        await page.waitForFunction(() => !document.getElementById("error").hidden, null, {timeout: 60000});
        assert.match(await page.locator("#error").textContent(), /WebGL2 and Canvas 2D/);
        assert.deepEqual(errors, []);
        console.log("Canvas 2D fallback passed demo input and Try reset");
    } finally {
        await page.close();
    }
}
