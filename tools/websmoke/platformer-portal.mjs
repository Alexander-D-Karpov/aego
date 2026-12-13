// Run against a static development export of examples/platformer-stable.
import assert from "node:assert/strict";
import { chromium, firefox } from "playwright-core";

const [base, ...requested] = process.argv.slice(2);
if (!base) throw new Error("Pass the URL of the exported platformer");
const cavern = "1e577dfb83b59d193381f5779a923364";
const main = "7a1e0c5b3d9f4a2e8c6b1d0f9e8a7c01";
for (const name of requested.length ? requested : ["chromium", "firefox"]) {
    assert.ok(["chromium", "firefox"].includes(name));
    const browser = name === "firefox"
        ? await firefox.launch({ executablePath: process.env.FIREFOX, headless: !process.env.DISPLAY,
            firefoxUserPrefs: { "webgl.force-enabled": true } })
        : await chromium.launch({ executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
            args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"] });
    try {
        const page = await browser.newPage({ viewport: { width: 768, height: 432 } });
        const errors = [];
        page.on("pageerror", e => errors.push(e.message));
        page.on("console", msg => { if (/\bERROR\b|panic:/.test(msg.text())) errors.push(msg.text()); });
        page.on("response", res => { if (res.status() >= 400 && !res.url().endsWith("/favicon.ico")) errors.push(res.status() + " " + res.url()); });
        const url = new URL(base);
        url.searchParams.set("scene", cavern);
        url.searchParams.set("bench", "1");
        await page.goto(url.href);
        const waitTicks = ticks => page.waitForFunction(min => {
            const error = document.querySelector("#error");
            if (error && !error.hidden) throw Error(error.textContent);
            return globalThis.aegoGame && JSON.parse(aegoGame.stats()).ticks >= min;
        }, ticks, { timeout: 90000, polling: 50 });
        const stats = () => page.evaluate(() => JSON.parse(aegoGame.stats()));
        await waitTicks(35);
        assert.equal((await stats()).sceneID, cavern);
        await page.locator("#game").click();
        await page.keyboard.down("d");
        for (let i = 0; i < 18 && (await stats()).sceneID === cavern; i++) {
            const start = (await stats()).ticks;
            await page.keyboard.down("Space");
            await waitTicks(start + 25);
            await page.keyboard.up("Space");
            await waitTicks(start + 36);
        }
        await page.keyboard.up("d");
        const after = await stats();
        assert.equal(after.sceneID, main, "keyboard traversal should activate the return portal");
        await waitTicks(after.ticks + 20);
        assert.ok((await stats()).draws > after.draws, "first level should render after returning");
        assert.deepEqual(errors, []);
        console.log(name, browser.version(), "cavern -> main at tick", after.ticks);
    } finally {
        await browser.close();
    }
}
