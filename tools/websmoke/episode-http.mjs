import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import http from "node:http";
import {deflateSync} from "node:zlib";

const faults = [
    "200","200-over-limit","206","206-wrong-range","206-wrong-length","206-truncated",
    "304","304-absent","304-wrong-id","416","etag","disconnect",
    "404","429","503","timeout","cors","redirect","offline","encoding","corrupt",
];

const bytes = 64;
const at = 13;
const tag = '"original"';

// Faults affect only the requested update. The running game keeps its original URLs.
export function deliveryServer() {
    const trials = new Map();
    function serve(req,res) {
        const url = new URL(req.url,"http://localhost");
        const trial = trials.get(url.pathname);
        if (!trial) return false;
        const {fault,raw,transfer,events} = trial;
        const headers = {"Cache-Control":"no-store","Content-Type":"application/octet-stream",ETag:tag};
        const range = /^bytes=(\d+)-(\d+)$/.exec(req.headers.range || "");
        const start = Number(range?.[1]), end = Number(range?.[2]);
        events.push({range:req.headers.range,ifRange:req.headers["if-range"],conditional:req.headers["if-none-match"]});
        if (fault.startsWith("304")) {
            const prime = fault==="304" && events.length===1;
            if (prime) {
                headers["Cache-Control"]="no-cache";
                res.writeHead(200,headers).end(raw);
            } else if (events.length===(fault==="304"?2:1)) {
                if (fault==="304-wrong-id") headers.ETag='"different"';
                res.writeHead(304,headers).end();
            } else res.writeHead(200,headers).end(raw);
            return true;
        }
        if (!range) {
            res.writeHead(400).end();
            return true;
        }
        const fragment = raw.subarray(start,end+1);
        const full = transfer==="full" && !fault.startsWith("206") && fault!=="etag" || fault.startsWith("200");
        switch(fault) {
        case "timeout":
            return true;
        case "429": case "404": case "503": case "416":
            res.writeHead(Number(fault),{...headers,"Retry-After":"0"}).end();
            return true;
        case "redirect":
            res.writeHead(307,{...headers,Location:"/unexpected"}).end();
            return true;
        case "disconnect":
            res.writeHead(206,{...headers,"Content-Range":`bytes ${start}-${end}/${raw.length}`,
                "Content-Length":fragment.length});
            res.write(fragment.subarray(0,2),()=>res.destroy());
            return true;
        case "etag":
            if (events.length>1) headers.ETag='"changed"';
            break;
        case "encoding":
            headers["Content-Encoding"]="deflate";
            if (!full) headers["Content-Range"]=`bytes ${start}-${end}/${raw.length}`;
            res.writeHead(full?200:206,headers).end(deflateSync(full?raw:fragment));
            return true;
        case "corrupt": {
            const bad = Buffer.from(raw);
            bad[0]^=1;
            res.writeHead(200,headers).end(bad);
            return true;
        }
        }
        if (full) res.writeHead(200,headers).end(raw);
        else {
            headers["Content-Range"]=`bytes ${fault==="206-wrong-range"?start+1:start}-${end}/${raw.length}`;
            if (fault==="206-wrong-length") headers["Content-Length"]=fragment.length-1;
            res.writeHead(206,headers);
            res.end(fault==="206-truncated" || fault==="206-wrong-length" ? fragment.subarray(1) : fragment);
        }
        return true;
    }
    return {serve,trials};
}

function checkResult(fault,trial,state) {
    const events = trial.events;
    const message = fault+" "+JSON.stringify({events,state}).slice(0,400);
    const codes = {
        "200-over-limit":/cache budget/,"206-wrong-range":/Content-Range/,"206-wrong-length":/Content-Length/,
        "206-truncated":/download size/,"416":/416.*reload/,etag:/archive changed.*reload/,
        disconnect:/Download failed|загрузить данные|download size/i,
        "404":/HTTP 404/,"429":/HTTP 429/,"503":/HTTP 503/,timeout:/timed out|Время загрузки/i,
        cors:/CORS/,redirect:/redirect|перенаправления/i,offline:/connection|сеть/i,
        encoding:/encoding|сжатие/i,corrupt:/checksum/,
    };
    if (codes[fault]) {
        assert.match(state.error||"",codes[fault],message);
        assert.equal(state.value,undefined,message);
    } else {
        assert.equal(state.error,undefined,message);
        assert.deepEqual(state.value,[...trial.raw.subarray(at,at+bytes)],message);
    }
    if (fault.startsWith("304")) {
        assert.equal(events.length,2,message);
        if (fault==="304") assert.equal(events[1].conditional,tag,message);
        else assert.equal(events[1].conditional,undefined,message);
        return;
    }
    if (fault==="etag") assert.equal(events[1].ifRange,tag,message);
    if (fault==="etag" || fault==="416") assert.match(state.retry,/reload the catalog/,message);
    if (fault==="offline") assert.equal(events.length,0,message);
    else if (["429","503","redirect","cors","disconnect","encoding"].includes(fault)) {
        assert.ok(events.length<=3 && events.length>0,message);
        if (["429","503"].includes(fault)) assert.equal(events.length,3,message);
    } else {
        const count = fault==="timeout" ? 3 : fault==="etag" || fault==="206-truncated" ? 2 : 1;
        assert.equal(events.length,count,message);
    }
}

async function probe({file,fault,name,foreign,at,bytes}) {
    const result = {};
    const delivery = aegoDelivery(document.documentElement.dataset.build,()=>{},{
        stall:fault==="timeout"?750:8000,ru:navigator.language.startsWith("ru"),
    });
    const read = delivery.archiveReader({...file,path:name,startup:[],
        size:fault==="200-over-limit"?64*1024*1024+1:file.size},testReaders[0].generation).read;
    try {
        if (fault.startsWith("304")) {
            const load = ()=>delivery.read("data/"+name,file.size,undefined,file.sha256);
            if (fault==="304") await load();
            result.value = [...(await load()).subarray(at,at+bytes)];
        } else if (fault==="cors") {
            result.value = [...await delivery.read(foreign,file.size,{at,length:bytes,identity:{}})];
        } else {
            if (fault==="etag") await read(at+bytes,bytes);
            result.value = [...await read(at,bytes)];
        }
    } catch (err) {
        result.error = err.message;
        if (fault==="etag" || fault==="416") {
            try { await read(at,bytes); } catch (e) { result.retry=e.message; }
        }
    } finally {
        delivery.cancel();
    }
    return result;
}

async function storageQuota(ctx,base) {
    const page = await ctx.newPage();
    try {
        await page.addInitScript(()=>{
            Object.defineProperty(navigator.storage,"estimate",{value:async()=>({quota:1<<20,usage:1<<20})});
        });
        await page.goto(base+"offline.html");
        const before = await page.evaluate(()=>caches.keys());
        await page.locator("#install").click();
        await page.waitForFunction(()=>!document.querySelector("#install").disabled);
        assert.match(await page.locator("#status").innerText(),/Not enough storage|Недостаточно места/);
        assert.equal(await page.locator("#play").isVisible(),false);
        assert.equal(await page.evaluate(async()=>!!await navigator.serviceWorker.getRegistration("./offline/")),false);
        assert.deepEqual(await page.evaluate(()=>caches.keys()),before);
    } finally {await page.close();}
}

export async function testDelivery(page,server,base,root,backend,transfer,layout,cache) {
    const data = path.join(root,"many-scenes",layout,"data");
    const listing = JSON.parse(fs.readFileSync(path.join(data,"files.json")));
    const archive = listing.files.find(f=>!f.startup?.length) || listing.files[0];
    const raw = fs.readFileSync(path.join(data,archive.path));
    const manifest = fs.readFileSync(path.join(data,listing.manifest.path));
    const target = ["web",page.context().browser().browserType().name(),backend,layout,cache,transfer].join("/");
    const other = http.createServer((req,res)=>{
        if (!server.serve(req,res)) res.writeHead(404).end();
    });
    await new Promise(resolve=>other.listen(0,"127.0.0.1",resolve));
    const original = await page.evaluate(()=>({frame:aegoGame.frames(),generation:testReaders[0].generation}));
    assert.equal(original.generation,listing.generation);
    try {
        const source = fs.readFileSync("app/export/web/delivery.js","utf8");
        assert.ok(fs.readFileSync(path.join(root,"many-scenes",layout,"loader.js"),"utf8").includes(source));
        await page.addScriptTag({content:source});
        for (const fault of faults) {
            const isManifest = fault.startsWith("304");
            const file = isManifest ? listing.manifest : archive;
            const name = [cache,fault,file.path].join("/");
            const resource = new URL("data/"+name,base);
            const trial = {fault,raw:isManifest?manifest:raw,transfer,events:[]};
            server.trials.set(resource.pathname,trial);
            const foreign = new URL(resource);
            foreign.port=String(other.address().port);
            if (fault==="offline") await page.context().setOffline(true);
            try {
                const state = await page.evaluate(probe,{file,fault,name,foreign:foreign.href,at,bytes});
                checkResult(fault,trial,state);
            } finally {
                if (fault==="offline") await page.context().setOffline(false);
                server.trials.delete(resource.pathname);
            }
        }
        await storageQuota(page.context(),base);
        await page.bringToFront();
        const frame = await page.evaluate(()=>aegoGame.frames());
        await page.waitForFunction(at=>aegoGame.frames()>at,Math.max(frame,original.frame));
        const verified = await page.evaluate(async archivePath=>{
            const a = testReaders.find(x=>x.path===archivePath);
            return {generation:testReaders[0].generation,error:!!document.querySelector("#error:not([hidden])"),
                bytes:a?[...await a.read(0,32)]:null};
        },archive.path);
        assert.equal(verified.generation,original.generation);
        assert.equal(verified.error,false);
        assert.deepEqual(verified.bytes,[...raw.subarray(0,32)]);
        for (const fault of [...faults,"quota"]) console.log("delivery",target+"/"+fault,"checked");
    } finally {
        other.closeAllConnections();
        other.close();
    }
}
