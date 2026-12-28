// Exercise an actual split release from a disposable origin, including a restart with the server offline.
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { chromium, firefox } from "playwright-core";

assert.ok(process.argv[2], "usage: offline.mjs <split-release-dir> [development-dir]");
const root = path.resolve(process.argv[2]);
const development = process.argv[3] && path.resolve(process.argv[3]);
const types = {".js":"text/javascript", ".html":"text/html", ".wasm":"application/wasm", ".json":"application/json"};
const list = JSON.parse(fs.readFileSync(path.join(root,"data/files.json")));
const pak = list.files.find(x => x.range);
assert.ok(pak && list.generation, "export a release with --split-levels first");
let fault = "", offline = false;
const server = http.createServer((req,res) => {
    if (offline) {req.socket.destroy(); return;}
    const url = new URL(req.url,"http://localhost");
    const base = url.pathname.startsWith("/dev/") ? development : root;
    const name = url.pathname.replace(/^\/(dev|release)\//,"") || "index.html";
    if (!base || !/^[\w.\/-]+$/.test(name) || name.startsWith("/") || name.split("/").includes("..")) {
        res.writeHead(404).end(); return;
    }
    const file = path.join(base,name);
    if (!fs.statSync(file,{throwIfNoEntry:false})?.isFile()) {res.writeHead(404).end();return;}
    const headers = {"Content-Type":types[path.extname(file)] || "application/octet-stream","Cache-Control":"no-store"};
    const size = fs.statSync(file).size;
    if (name === "data/" + pak.path && fault) {
        if (fault === "disconnect") {req.socket.destroy();return;}
        const body = fs.readFileSync(file);
        body[0] ^= 1;
        res.writeHead(200,headers).end(body);return;
    }
    const range = req.headers.range?.match(/^bytes=(\d+)-(\d+)$/);
    if (range) {
        const start=Number(range[1]), end=Number(range[2]);
        res.writeHead(206,{...headers,"Content-Range":"bytes "+start+"-"+end+"/"+size});
        fs.createReadStream(file,{start,end}).pipe(res);
    } else {
        res.writeHead(200,headers);
        fs.createReadStream(file).pipe(res);
    }
});
await new Promise(resolve => server.listen(0,"127.0.0.1",resolve));
const addr = "http://127.0.0.1:" + server.address().port;
const base = addr + "/release/";
const timeout = 90000;

async function play(context, url, canvas) {
    const page = await context.newPage();
    page.on("pageerror", err => console.error(err.message));
    await page.goto(url,{timeout});
    await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 4 || document.querySelector("#error:not([hidden])"), null, {timeout});
    const result = await page.evaluate(() => ({
        error:document.querySelector("#error:not([hidden])")?.textContent,
        renderer:globalThis.aegoGame && JSON.parse(aegoGame.stats()).renderer,
        frames:globalThis.aegoGame?.frames(),
        build:document.documentElement.dataset.build
    }));
    assert.ok(result.frames >= 4 && !result.error && result.renderer, JSON.stringify(result));
    assert.equal(result.renderer === "Canvas 2D", canvas, JSON.stringify(result));
    console.log(url.slice(addr.length), JSON.stringify(result));
    return page;
}

async function check(type,canvas) {
    offline=false;
    fault="";
    const name=type.name();
    console.log(name,canvas?"canvas2d":"webgl2");
    const browser = await type.launch(type === chromium ?
        {executablePath:process.env.CHROMIUM||"/usr/bin/chromium", args:["--mute-audio", ...(canvas?["--disable-webgl"]:["--use-gl=angle","--use-angle=gl","--ignore-gpu-blocklist"])]} :
        {executablePath:process.env.FIREFOX, headless:!process.env.DISPLAY, firefoxUserPrefs:{"webgl.disabled":canvas,"webgl.force-enabled":!canvas,"media.volume_scale":"0.0"}});
    try {
        const context = await browser.newContext({locale:canvas?"ru-RU":"en-US",viewport:{width:860,height:540}});
        if (development) await (await play(context, addr+"/dev/",canvas)).close();
        await (await play(context, base,canvas)).close();
        const setup = await context.newPage();
        await setup.goto(base+"offline.html");
        const button = setup.locator("#install");
        for (const failure of ["disconnect","corrupt"]) {
            fault=failure;
            await button.click();
            await setup.waitForFunction(() => !document.getElementById("install").disabled, null, {timeout});
            assert.ok(await setup.locator("#play").isHidden());
            assert.deepEqual(await setup.evaluate(() => caches.keys()), []);
        }
        fault="";
        const second = await context.newPage();
        await second.goto(base+"offline.html");
        await Promise.all([setup,second].map(async page => {
            await page.click("#install");
            await page.waitForSelector("#play:visible",{timeout});
        }));
        const installed = await setup.evaluate(() => caches.keys());
        assert.equal(installed.length,1);
        offline=true;
        const one = await play(context,base+"offline/",canvas);
        const two = await play(context,base+"offline/index.html",canvas);
        for (const page of [one,two]) {
            const result=await page.evaluate(async filename => {
                const response=await fetch("data/"+filename,{headers:{Range:"bytes=1-9"}});
                return [response.status,response.headers.get("Content-Range"),Array.from(new Uint8Array(await response.arrayBuffer()))];
            },pak.path);
            assert.deepEqual(result,[206,"bytes 1-9/"+pak.size,Array.from(fs.readFileSync(path.join(root,"data",pak.path)).subarray(1,10))]);
        }
        await one.close();
        await two.reload();
        await two.waitForFunction(() => globalThis.aegoGame?.frames()>=4,null,{timeout});
        await two.close();
        assert.deepEqual(await setup.evaluate(() => caches.keys()),installed);
        await setup.evaluate(() => caches.keys().then(keys => Promise.all(keys.map(k => caches.delete(k)))));
        const empty = await context.newPage();
        const missing=await empty.goto(base+"offline/");
        assert.equal(missing.status(),503);
        assert.equal(await empty.evaluate(() => !!globalThis.aegoGame),false);
        await empty.close();
        offline = false;
        await setup.reload();
        fault = "corrupt";
        await button.click();
        await setup.waitForFunction(() => !document.getElementById("install").disabled, null, {timeout});
        assert.ok(await setup.locator("#play").isHidden());
        fault = "";
        await button.click();
        await setup.waitForSelector("#play:visible", {timeout});
        assert.deepEqual(await setup.evaluate(() => caches.keys()), installed);
        offline = true;
        await (await play(context,base+"offline/",canvas)).close();
        console.log(name,"faults, two installs, two offline players, range, restart, eviction and repair passed");
    } finally {await browser.close();}
}

try {
    let count = 0;
    for (const type of [chromium,firefox]) {
        for(const canvas of [false,true]) {
            if (process.env.AEGO_OFFLINE_CASE && process.env.AEGO_OFFLINE_CASE !== type.name()+"/"+(canvas?"canvas2d":"webgl2")) continue;
            await check(type,canvas);
            count++;
        }
    }
    assert.ok(count, "AEGO_OFFLINE_CASE matched no browser/backend pair");
} finally {server.closeAllConnections();server.close();}
