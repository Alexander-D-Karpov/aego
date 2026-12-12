// Compare the visible release tilemap with the editor's pre-export cell IDs.
import assert from "node:assert/strict";
import {chromium, firefox} from "playwright-core";
import {PNG} from "pngjs";

const [url, matrix] = process.argv.slice(2);
const expected = JSON.parse(matrix);
assert.ok(new Set(expected.flat()).size > 1, "fixture should distinguish terrain classes");
function tileAt(image, x, y) {
    const i = 4 * (y * image.width + x);
    for (let c = 0; c < 3; c++) {
        if (image.data[i+c] > 180 && image.data[i+(c+1)%3] < 60 && image.data[i+(c+2)%3] < 60) return c+1;
    }
    return 0;
}
for (const [name, type, options] of [
    ["Chromium", chromium, {executablePath: process.env.CHROMIUM || "/usr/bin/chromium",
        args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader"]}],
    ["Firefox", firefox, {executablePath: process.env.FIREFOX || undefined, headless: !process.env.DISPLAY,
        firefoxUserPrefs: {"webgl.force-enabled": true}}],
]) {
    const browser = await type.launch(options);
    try {
        const page = await browser.newPage({viewport: {width: 768, height: 512}, deviceScaleFactor: 1});
        const errors = [];
        page.on("pageerror", e => errors.push(e.message));
        await page.goto(url);
        await page.waitForFunction(() => {
            const error = document.querySelector("#error");
            if (error && !error.hidden) throw new Error(error.textContent);
            return globalThis.aegoGame?.frames() >= 15;
        }, null, {timeout: 90000});
        const img = PNG.sync.read(await page.locator("#game").screenshot());
        let left = img.width, top = img.height, right = -1, bottom = -1;
        for (let y = 0; y < img.height; y++) {
            for (let x = 0; x < img.width; x++) {
                if (tileAt(img, x, y)) {
                    left = Math.min(left,x); right = Math.max(right,x);
                    top = Math.min(top,y); bottom = Math.max(bottom,y);
                }
            }
        }
        const w = (right-left+1)/expected[0].length, h = (bottom-top+1)/expected.length;
        assert.ok(w >= 3 && h >= 3, name+" did not render the terrain");
        const actual = expected.map((row,y) => row.map((_,x) =>
            tileAt(img, Math.floor(left+(x+.5)*w), Math.floor(top+(y+.5)*h))));
        assert.deepEqual(actual, expected, name+" rendered different tile IDs");
        assert.deepEqual(errors, []);
        console.log(name, browser.version(), actual.flat().length, "rendered cells match the editor");
    } finally {
        await browser.close();
    }
}
