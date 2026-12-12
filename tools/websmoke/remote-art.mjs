import assert from "node:assert/strict";
import { chromium, firefox } from "playwright-core";

const [, , engine, url] = process.argv;
const browser = engine === "chromium"
    ? await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium", args: ["--no-sandbox"] })
    : await firefox.launch();

try {
    const page = await browser.newPage({ viewport: { width: 1024, height: 768 } });
    const errors = [];
    page.on("pageerror", e => errors.push(String(e)));
    const commands = new Map();
    const pressures = [];
    const waiters = new Map();
    const loseAck = new Set(["stroke-end", "undo", "save"]);
    const lost = new Set();
    function received(ack) {
        const kind = commands.get(ack.commandId);
        if (kind && waiters.has(kind)) {
            waiters.get(kind)(ack);
            waiters.delete(kind);
        }
    }
    // Let the real host commit, then disconnect before the tablet sees its ACK.
    await page.routeWebSocket("**/api/art/socket", client => {
        const host = client.connectToServer();
        client.onMessage(payload => {
            const msg = JSON.parse(payload);
            if (msg.commandId) commands.set(msg.commandId, msg.kind);
            for (const point of msg.points || []) pressures.push(point.pressure);
            host.send(payload);
        });
        host.onMessage(payload => {
            const ack = JSON.parse(payload);
            const kind = commands.get(ack.commandId);
            if (loseAck.has(kind) && !lost.has(kind) && ack.ok) {
                lost.add(kind);
                host.close();
                client.close();
                return;
            }
            client.send(payload);
            received(ack);
        });
    });
    page.on("response", async response => {
        if (new URL(response.url()).pathname !== "/api/art/command") return;
        try {
            const ack = await response.json();
            const req = response.request().postDataJSON();
            assert.equal(ack.commandId, req.commandId);
            assert.equal(commands.get(req.commandId), req.kind);
            assert.equal(ack.duplicate, true);
            received(ack);
        } catch (error) { errors.push(String(error)); }
    });
    await page.goto(url);
    await page.waitForFunction(() => document.querySelector("#dim-info")?.textContent === "32×32");
    assert.equal(new URL(page.url()).hash, "");
    const box = await page.locator("#cv").boundingBox();
    const x = box.x + box.width / 2, y = box.y + box.height / 2;
    const command = kind => new Promise((resolve, reject) => {
        const timer = setTimeout(() => reject(new Error("Missing art socket reply for " + kind)), 10000);
        waiters.set(kind, ack => {clearTimeout(timer); resolve(ack);});
    });
    const end = command("stroke-end");
    await page.mouse.move(x,y);
    await page.mouse.down();
    await page.mouse.move(x+box.width/8,y,{steps:3});
    await page.mouse.up();
    assert.equal((await end).undoCount,1);
    for (const [kind, count] of [["undo",0],["redo",1],["save",1]]) {
        const reply = command(kind);
        await page.locator("#btn-"+kind).click();
        const ack = await reply;
        assert.equal(ack.ok,true,ack.message);
        assert.equal(ack.undoCount,count);
        if (kind === "save") assert.equal(ack.dirty,false);
    }
    // Browsers report zero pressure on pen release. The final moved point
    // must retain the last contact pressure instead of expanding the brush.
    pressures.length = 0;
    const penEnd = command("stroke-end");
    await page.locator("#cv").evaluate(canvas => {
        document.querySelector("#pressure-enabled").checked = true;
        document.querySelector("#pressure-curve").value = "1";
        const rect = canvas.getBoundingClientRect();
        for (const [type, fraction, pressure, buttons] of [
            ["pointerdown", 0.15, 0.25, 1], ["pointermove", 0.25, 0.5, 1], ["pointerup", 0.35, 0, 0]
        ]) canvas.dispatchEvent(new PointerEvent(type, {
            bubbles: true, pointerType: "pen", pointerId: 23, button: 0, buttons, pressure,
            clientX: rect.left + rect.width * fraction, clientY: rect.top + rect.height * 0.2
        }));
    });
    assert.equal((await penEnd).undoCount, 2);
    assert.deepEqual(pressures, [0.25, 0.5, 0.5]);
    const restore = command("undo");
    await page.locator("#btn-undo").click();
    assert.equal((await restore).dirty, false);
    await page.waitForFunction(() => [...document.querySelectorAll(".frame-thumb")].every(img => img.naturalWidth > 0));
    const frameFetch = page.waitForResponse(r => {
        const q = new URL(r.url()).searchParams;
        return q.has("frame") && q.get("thumbnail") === "0" && r.status() === 200;
    });
    await page.locator("#btn-frame-play").click();
    assert.equal((await frameFetch).headers()["content-type"], "image/png");
    await page.waitForFunction(() => document.querySelector("#frame-counter").textContent === "2 / 2");
    await page.locator("#btn-frame-play").click();
    let droppedPoll = false;
    await page.route("**/api/art/state", async route => {
        if (!droppedPoll && route.request().headers()["if-none-match"]) {
            droppedPoll = true;
            await route.abort("failed");
        } else await route.continue();
    });
    await page.waitForFunction(() => document.querySelector("#status").textContent.startsWith("Reconnecting"));
    await page.waitForFunction(() => document.querySelector("#status").textContent.startsWith("Connected"));
    assert.deepEqual(lost, loseAck);
    assert.deepEqual(errors,[]);
} finally {
    await browser.close();
}
