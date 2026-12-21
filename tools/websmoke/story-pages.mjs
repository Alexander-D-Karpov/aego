// Exercise the exported JS loader and player with a ten-minute, numbered movie.
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
const {chromium, firefox} = await import(process.env.PLAYWRIGHT_MODULE ?? "playwright-core");
const [root, wasm, out] = process.argv.slice(2);
const index = JSON.parse(fs.readFileSync(path.join(root,"data/files.json")));
const [pak] = index.files;
assert.ok(pak.range && pak.startup.length);
index.wasm = fs.statSync(wasm).size;
const files = new Map([
    ["/game.wasm", wasm], ["/loader.js", path.join(root,"loader.js")],
    ["/wasm_exec.js", path.join(root,"wasm_exec.js")],
    ["/data/"+index.manifest.path,path.join(root,"data",index.manifest.path)],
]);
const archive = fs.readFileSync(path.join(root,"data",pak.path));
assert.equal(archive.length,pak.size);
const template = fs.readFileSync(path.join(root,"index.html"),"utf8")
    .replace(/<script src="audio-worker-host\.js[^"]*"><\/script>/,"");
let state;
const server = http.createServer((req,res)=>{
    const url = new URL(req.url,"http://localhost").pathname;
    res.setHeader("Cache-Control","no-store");
    if (url==="/") { res.setHeader("Content-Type","text/html"); res.end(template); return; }
    if (url==="/favicon.ico") { res.writeHead(204).end(); return; }
    if (url==="/data/files.json") { res.end(JSON.stringify(index)); return; }
    if (files.has(url)) {
        res.setHeader("Content-Type",url.endsWith(".js") ? "text/javascript" : "application/octet-stream");
        fs.createReadStream(files.get(url)).pipe(res);
        return;
    }
    if (url!=="/data/"+pak.path) { res.writeHead(404).end(); return; }
    const range = /^bytes=(\d+)-(\d+)$/.exec(req.headers.range);
    if (!range || +range[2]>=pak.size || +range[1]>+range[2]) { res.writeHead(416).end(); return; }
    const {status, requests} = state;
    const phase = req.headers["x-phase"];
    const at = status===206 ? +range[1] : 0;
    const end = status===206 ? +range[2]+1 : pak.size;
    const row = {phase,at,length:end-at,status};
    requests.push(row);
    res.statusCode=status;
    res.setHeader("Content-Length",end-at);
    if (status===206) res.setHeader("Content-Range",`bytes ${at}-${end-1}/${pak.size}`);
    if (phase==="broken" || phase==="worker-broken" || phase==="cancel" || phase==="disconnect") {
        res.write(archive.subarray(at,at+128));
        if (phase==="cancel") {
            res.on("close",()=>{row.aborted=!res.writableEnded;});
        } else {
            setTimeout(()=>res.destroy(),40);
        }
        return;
    }
    res.end(archive.subarray(at,end));
});

async function probe(browser,name,renderer,status) {
    const id = [name,renderer,"http",status,"seek","disconnect"].join("-");
    state={status,requests:[]};
    const page = await browser.newPage({viewport:{width:480,height:270}});
    const errors=[];
    page.on("pageerror",e=>errors.push(e.stack || e.message));
    page.on("console",m=>{if(m.text().includes("panic:")) console.error(m.text());});
    try {
        await page.addInitScript(({canvas,partial})=>{
            if (canvas) {
                const get=HTMLCanvasElement.prototype.getContext;
                HTMLCanvasElement.prototype.getContext=function(kind,...args) {
                    return kind==="webgl2" ? null : get.call(this,kind,...args);
                };
            }
            const fetch=globalThis.fetch;
            globalThis.fetch=async (url,options)=>{
                if (!options?.headers?.Range) return fetch(url,options);
                const phase=globalThis.pagePhase??"boot";
                options.headers["X-Phase"]=phase;
                const response=await fetch(url,options);
                if (phase==="cancel") globalThis.firstChunk=true;
                return response;
            };
            globalThis.storyRequest={request:"{}", paged:true,partial};
            globalThis.pagePhase=location.search==="?break" ? "disconnect" : "boot";
        },{canvas:renderer==="canvas2d",partial:status===206});
        const origin="http://127.0.0.1:"+server.address().port;
        if (status===200) {
            await page.goto(origin+"/?break");
            await page.waitForFunction(()=>!document.querySelector("#error").hidden);
            assert.equal(await page.evaluate(()=>!!globalThis.aegoData),false);
            assert.equal(state.requests.length,1);
        }
        await page.goto(origin);
        await page.waitForFunction(()=>globalThis.storyResult || globalThis.storyError ||
            !document.querySelector("#error").hidden, null,{timeout:60000});
        const [result, failure]=await page.evaluate(()=>[globalThis.storyResult,
            globalThis.storyError||document.querySelector("#error").textContent]);
        assert.ok(result,id+" "+failure);
        const report=JSON.parse(result);
        assert.deepEqual(report.Seeks,[600,600,2399,0,1200,1800,2000,600,600]);
        assert.equal(report.Cancelled,status===206);
        assert.equal(report.Renderer==="Canvas 2D",renderer==="canvas2d");
        await page.waitForTimeout(150);
        assert.deepEqual(errors,[]);
        const requests=state.requests;
        if (status===206) {
            assert.equal(report.Fallback,26);
            assert.equal(report.Recovered,887);
            assert.ok(report.WorkerFailure);
            assert.equal(requests.filter(r=>r.phase==="worker-broken").length,1);
            assert.ok(requests.some(r=>r.phase==="worker-retry"));
            assert.ok(requests.find(r=>r.phase==="cancel")?.aborted,"network transfer survived close");
            assert.equal(requests.filter(r=>r.phase==="broken").length,1);
            assert.ok(!requests.some(r=>["seek-1","seek-8"].includes(r.phase)));
        } else assert.deepEqual(requests.map(r=>r.phase),["disconnect","boot"]);
        fs.writeFileSync(path.join(out,id+".json"),JSON.stringify({...report,requests,
            archive:pak.size,status,browser:name,version:browser.version(),renderer}),{flag:"wx"});
        console.log("PASS",id,report.Renderer,requests.length,"archive requests");
    } finally { await page.close(); }
}

await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
try {
    for (const name of ["chromium","firefox"]) {
        const browser = name === "firefox" ?
            await firefox.launch({firefoxUserPrefs:{"media.volume_scale":"0.0","webgl.force-enabled":true}}) :
            await chromium.launch({executablePath:process.env.CHROMIUM || "/usr/bin/chromium",args:["--mute-audio","--enable-unsafe-swiftshader","--use-angle=swiftshader"]});
        try {
            for (const renderer of ["webgl2","canvas2d"]) {
                for (const status of [206,200]) await probe(browser,name,renderer,status);
            }
        } finally { await browser.close(); }
    }
} finally {server.close();}
