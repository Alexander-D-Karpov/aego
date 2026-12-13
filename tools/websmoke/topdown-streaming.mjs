// Run against a development export of examples/topdown.
import assert from "node:assert/strict";
import { chromium, firefox } from "playwright-core";

const [base, ...requested] = process.argv.slice(2);
if (!base) throw new Error("Pass the URL of the exported top-down example");
for (const name of requested.length ? requested : ["chromium", "firefox"]) {
    assert.ok(["chromium", "firefox"].includes(name));
    const browser = name === "firefox"
        ? await firefox.launch({executablePath: process.env.FIREFOX, headless: !process.env.DISPLAY,
            firefoxUserPrefs: {"webgl.force-enabled": true}})
        : await chromium.launch({executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
            args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"]});
    try {
        const page = await browser.newPage({viewport: {width: 768, height: 432}});
        const errors = [];
        page.on("pageerror", e => errors.push(e.message));
        page.on("console", msg => { if (/\bERROR\b|panic:/.test(msg.text())) errors.push(msg.text()); });
        const url = new URL(base);
        url.searchParams.set("bench", "1");
        await page.goto(url.href);
        const waitForRegions = visited => page.waitForFunction(min => {
            const error = document.querySelector("#error");
            if (error && !error.hidden) throw Error(error.textContent);
            if (!globalThis.aegoGame) return false;
            const counters = JSON.parse(aegoGame.stats()).moduleCounters;
            return counters?.["tiles.levels.active"] >= 1 && counters["tiles.levels.visited"] >= min;
        }, visited, {timeout: 90000, polling: 50});
        await waitForRegions(0);
        await page.locator("#game").click();
        await page.evaluate(() => {
            if (!PerformanceObserver.supportedEntryTypes.includes("longtask")) return;
            const summary = {count: 0, longestMs: 0};
            const collect = entries => {
                for (const entry of entries) {
                    summary.count++;
                    summary.longestMs = Math.max(summary.longestMs, entry.duration);
                }
            };
            const observer = new PerformanceObserver(list => collect(list.getEntries()));
            observer.observe({type: "longtask"});
            window.readStreamingTasks = () => {
                collect(observer.takeRecords());
                return summary;
            };
        });
        const samples = [];
        async function sample(phase) {
            const state = await page.evaluate(() => {
                const {ticks, frames, heapBytes, gc, moduleCounters} = JSON.parse(aegoGame.stats());
                return {ticks, frames, heapBytes, gc, active: moduleCounters["tiles.levels.active"],
                    visited: moduleCounters["tiles.levels.visited"], timeMs: performance.now(),
                    longTasks: window.readStreamingTasks?.() ?? null};
            });
            samples.push({phase, ...state});
        }
        await sample("start");
        await page.keyboard.press("F5");
        await page.waitForFunction(() => {
            const slot = aegoGame.userRead("saves/quick.aesave");
            return slot?.includes("tiles.levels") && slot.includes("70d00000000000000000000000000010");
        }, null, {timeout: 30000});
        await page.keyboard.down("w");
        await waitForRegions(1);
        await page.keyboard.up("w");
        await sample("departed");
        await page.keyboard.down("s");
        await waitForRegions(2);
        await page.keyboard.up("s");
        await sample("returned");
        await page.keyboard.press("F9");
        await page.waitForFunction(() => {
            const stats = JSON.parse(aegoGame.stats()).moduleCounters;
            return stats?.["tiles.levels.active"] === 1 && stats["tiles.levels.visited"] === 1;
        }, null, {timeout: 30000});
        assert.deepEqual(errors, []);
        await sample("restored");
        console.log(JSON.stringify({browser: name, version: browser.version(), samples}));
        console.log(name, browser.version(), "saved, visited two regions and restored the earlier slot");
    } finally {
        await browser.close();
    }
}
