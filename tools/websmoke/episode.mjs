// Run exported games without a project or editor. Retain the loader readers before Go takes ownership.
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { chromium, firefox } from "playwright-core";

import {deliveryServer,testDelivery} from "./episode-http.mjs";
import {missingChapter,offlineEpisode} from "./episode-offline.mjs";

const root = path.resolve(process.argv[2]);
const deliveryOnly = process.argv[3]==="delivery";
const mime = {".js":"text/javascript", ".html":"text/html", ".wasm":"application/wasm", ".json":"application/json"};
const transfers = [];
const delivery = deliveryServer();
const headerSize = 52;
let offline = false;
const server = http.createServer((req,res) => {
    if (offline) return req.socket.destroy();
    if (delivery.serve(req,res)) return;
    const match = new URL(req.url,"http://localhost").pathname.match(/^\/(range|full)\/(one-video|many-scenes|combined|base)\/(single|multiple)\/([\w./-]*)$/);
    if (!match || match[4].split("/").includes("..")) return res.writeHead(404).end();
    const [,transfer,scenario,layout,name] = match;
    const file = path.join(root,scenario,layout,name || "index.html");
    const stat = fs.statSync(file,{throwIfNoEntry:false});
    if (!stat?.isFile()) return res.writeHead(404).end();
    const headers = {"Content-Type":mime[path.extname(file)] || "application/octet-stream",
        "Cache-Control":"public, max-age=3600, immutable"};
    let start = 0, end = stat.size - 1, status = 200;
    if (name.endsWith(".aepak")) {
        const range = /^bytes=(\d+)-(\d+)$/.exec(req.headers.range || "");
        if (transfer === "range" && range) {
            start = Number(range[1]);
            end = Number(range[2]);
            if (start > end || end >= stat.size) return res.writeHead(416).end();
            status = 206;
            headers["Content-Range"] = "bytes " + start + "-" + end + "/" + stat.size;
        }
        transfers.push({name:path.basename(file),status,start,end});
    }
    res.writeHead(status,{...headers,"Content-Length":end-start+1});
    fs.createReadStream(file,{start,end}).pipe(res);
});

function expected(scenario,layout) {
    const dir = path.join(root,scenario,layout,"data");
    const listing = JSON.parse(fs.readFileSync(path.join(dir,"files.json")));
    const files = listing.files.filter(entry => entry.range);
    assert.ok(files.length && (files.length === 1) === (layout === "single"), scenario+"/"+layout);
    let count = 0, bytes = 0;
    const headers = {};
    const initial = new Set();
    for (const file of files) {
        for (const [at,n] of file.startup || []) {
            assert.ok(at >= 0 && n > 0 && at+n <= file.size);
            initial.add(file.path);
            bytes += n;
            count++;
        }
        const raw = fs.readFileSync(path.join(dir,file.path));
        assert.equal(raw.length,file.size);
        headers[file.path] = [...raw.subarray(0,headerSize+32)];
    }
    assert.ok(count > 0 && count <= 2048 && bytes > 0 && bytes <= 32*1024*1024);
    assert.equal(new Set(Object.values(headers).map(String)).size,files.length);
    const pages = JSON.parse(fs.readFileSync(path.join(root,scenario+"-"+layout+".json"))) || [];
    return {generation:listing.generation,headers,initial,
        pages:pages.map(([i,at,n])=>[files[i].path,at,n])};
}

async function check(browser, backend, transfer, scenario, layout) {
    const url = "http://127.0.0.1:" + server.address().port + "/" + [transfer,scenario,layout,""].join("/");
    const reference = expected(scenario,layout);
    const ctx = await browser.newContext({locale:backend==="canvas2d"?"ru-RU":"en-US",viewport:{width:860,height:540}});
    try {
        await ctx.addInitScript(() => {
            let data;
            Object.defineProperty(globalThis, "aegoData", {
                configurable:true, get:() => data,
                set(value) {
                    if (value?.archives) {
                        globalThis.testReaders = value.archives;
                        globalThis.archiveReads = [];
                        for (const a of value.archives) {
                            const read = a.read;
                            a.read = async (at,n,signal) => {
                                const bytes = await read(at,n,signal);
                                globalThis.archiveReads.push([a.path,at,bytes.length]);
                                return bytes;
                            };
                        }
                    }
                    data = value;
                }
            });
        });
        const page = await ctx.newPage();
        const failures = [];
        page.on("pageerror", e => failures.push(e.message));
        for (const cache of ["cold","warm"]) {
            transfers.length = 0;
            await page.goto(url);
            await page.waitForFunction(() => globalThis.aegoGame?.frames()>=4 || document.querySelector("#error:not([hidden])"));
            const error = await page.evaluate(() => document.querySelector("#error:not([hidden])")?.textContent);
            assert.equal(error, undefined, url);
            if (scenario==="one-video") {
                await page.waitForFunction(pages => pages.some(([path,at,n]) =>
                    globalThis.archiveReads?.some(([file,start,size]) => file===path && start===at && n===size)), reference.pages);
            } else if (cache==="cold") {
                assert.deepEqual(new Set(transfers.map(t=>t.name)), reference.initial,
                    "only startup packages may transfer before the archive probe");
            }
            const state = await page.evaluate(async bytes => {
                const error = document.querySelector("#error:not([hidden])");
                if (error) return {error:error.textContent};
                const readers = globalThis.testReaders;
                const headers = await Promise.all(readers.map(async a=>[a.path, [...await a.read(0,bytes)]]));
                return {headers:Object.fromEntries(headers), generations:readers.map(a=>a.generation),
                    renderer:JSON.parse(aegoGame.stats()).renderer, frames:aegoGame.frames()};
            }, headerSize+32);
            assert.ok(state.frames>=4 && state.renderer,JSON.stringify(state));
            assert.equal(state.renderer==="Canvas 2D",backend==="canvas2d",state.renderer);
            assert.deepEqual(state.headers,reference.headers);
            assert.ok(state.generations.every(v=>v===reference.generation));
            assert.deepEqual(failures,[]);
            for (const item of transfers) {
                assert.ok(Object.hasOwn(reference.headers,item.name));
                assert.equal(item.status,transfer==="range" ? 206 : 200);
            }
            if (cache==="cold") assert.deepEqual(new Set(transfers.map(x=>x.name)),new Set(Object.keys(reference.headers)));
            const variant = ["web",browser.browserType().name(),backend,layout,cache,transfer,scenario].join("/");
            if (deliveryOnly) {
                await testDelivery(page,delivery,url,root,backend,transfer,layout,cache);
                assert.deepEqual(failures,[]);
            }
            console.log("archives",variant,"checked");
        }
        if (scenario==="combined") {
            const slot = await missingChapter(page,url,backend,fs.readFileSync(path.join(root,"night.aesave"),"utf8"),transfer);
            assert.deepEqual(failures,[]);
            await page.close();
            await offlineEpisode(ctx,url,backend,reference,transfer,slot,value=>{offline=value;});
        }
    } finally {await ctx.close();}
}

await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
try {
    let count = 0;
    for (const type of [chromium,firefox]) {
        for (const backend of ["canvas2d","webgl2"]) {
            const key = type.name()+"/"+backend;
            if (process.env.AEGO_EPISODE_CASE && process.env.AEGO_EPISODE_CASE!==key) continue;
            const canvas = backend==="canvas2d";
            const browser = await type.launch(type===chromium ?
                {executablePath:process.env.CHROMIUM||"/usr/bin/chromium",args:["--mute-audio",...(canvas?["--disable-webgl"]:["--use-gl=angle","--use-angle=gl","--ignore-gpu-blocklist"])]} :
                {executablePath:process.env.FIREFOX,headless:!process.env.DISPLAY,firefoxUserPrefs:{"webgl.disabled":canvas,"webgl.force-enabled":!canvas,"media.volume_scale":"0.0"}});
            try {
                console.log(key,browser.version());
                for (const scenario of deliveryOnly?["many-scenes"]:["one-video","many-scenes","combined"]) {
                    for (const layout of ["single","multiple"]) {
                        for (const transfer of ["range","full"]) {
                            if (process.argv[3] && !deliveryOnly && process.argv[3]!==[scenario,layout,transfer].join("/")) continue;
                            await check(browser,backend,transfer,scenario,layout);
                            count++;
                        }
                    }
                }
            } finally {await browser.close();}
        }
    }
    assert.ok(count,"AEGO_EPISODE_CASE matched no browser/backend");
} finally {server.closeAllConnections();server.close();}
