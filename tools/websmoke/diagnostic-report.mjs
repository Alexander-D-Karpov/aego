import assert from "node:assert/strict";

async function verifyReport(page, expected) {
    const details = page.locator("#diagnostics");
    await details.locator("summary").click();
    const text = await details.locator("pre").innerText();
    const value = JSON.parse(text);
    const link = await details.locator("a").getAttribute("href");
    assert.equal(decodeURIComponent(link.slice(link.indexOf(",") + 1)), text);
    assert.match(await details.locator("p").innerText(), /JS\/WASM/);
    const build = await page.locator("html").getAttribute("data-build");
    assert.match(build, /^[0-9a-f]{12}$/);
    assert.deepEqual(value, {version:1, target:"web", build, ...expected, nativeDump:false, replay:false});
    assert.ok(text.length < 512);
    assert.doesNotMatch(text, /private-marker|localhost|127\.0\.0\.1/);
}

export async function checkReports(ctx, base, key, renderer) {
    const sent = [];
    await ctx.route("**/*", route => {
        const req = route.request();
        const url = new URL(req.url());
        if (url.origin !== new URL(base).origin || req.method() !== "GET") {
            sent.push(req.method());
            return route.abort();
        }
        return route.continue();
    });
    const game = await ctx.newPage();
    await game.goto(base + "?private-marker");
    await game.waitForFunction(() => globalThis.aegoGame?.frames() >= 6 && !document.getElementById("loader"));
    const requests = [];
    game.on("request",req => requests.push(req.resourceType()));
    await game.evaluate(() => {
        globalThis.aegoFault("worker");
        globalThis.aegoFault("private-marker");
        globalThis.aegoFail("private-marker");
    });
    await verifyReport(game, {stage:"play", cause:"worker", wasm:true, renderer});
    assert.deepEqual(requests, []);
    console.log("diagnostics web/" + key + "/supported checked");
    await game.close();

    const unavailable = await ctx.newPage();
    await unavailable.addInitScript(() => Object.defineProperty(globalThis, "WebAssembly", {value:undefined}));
    await unavailable.goto(base + "?private-marker");
    await verifyReport(unavailable, {stage:"startup", cause:"host", wasm:false, renderer:"unknown"});
    assert.deepEqual(sent, []);
    console.log("diagnostics web/" + key + "/unavailable checked");
    await unavailable.close();
}
