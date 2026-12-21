// Run a Last Signal recording or the two-player routes on packaged browser data.
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { createHash } from "node:crypto";
const { chromium, firefox } = await import(process.env.PLAYWRIGHT_MODULE ?? "playwright-core");
const [dir, wasm, tape, output] = process.argv.slice(2);
const crew = tape === "--crew";
const trace = crew ? undefined : JSON.parse(fs.readFileSync(tape, "utf8"));
const hash = crew ? undefined : createHash("sha256").update(Buffer.from(trace.Tape, "base64")).digest("hex");
const cases = [];
for (const language of ["en","ru"]) {
    if (crew) {
        for (const route of ["reject","single-load","seal","open","skip","cancel-before","resume-after","retry","revisit"]) {
            cases.push({language, route, fps:60, audio:true});
        }
    } else {
        for (const fps of [30,60,144]) for (const audio of [true,false]) cases.push({language,fps,audio});
    }
}
const root = fs.realpathSync(dir);
const data = JSON.parse(fs.readFileSync(path.join(root, "data/files.json"), "utf8"));
const resources = new Map([
    ["/runner.wasm", [wasm, "application/wasm"]],
    ["/wasm_exec.js", [path.join(root, "wasm_exec.js"), "text/javascript"]],
]);
for (const item of [data.manifest, ...data.files]) {
    const file = fs.realpathSync(path.join(root, "data", item.path));
    assert.ok(file.startsWith(root + path.sep) && fs.statSync(file).size === item.size);
    resources.set("/" + item.path, [file, "application/octet-stream"]);
}
const server = http.createServer((req, res) => {
    if (req.url === "/") {
        res.writeHead(200, {"Content-Type": "text/html"});
        res.end(`<!doctype html><meta charset="utf-8"><body style="margin:0">
            <script src="/wasm_exec.js"></script>
            <canvas data-aego style="width:100vw;height:100vh"></canvas>
            <button onclick="window.aegoAudioContext=new AudioContext(); aegoAudioContext.resume(); this.remove()"
                style="position:absolute;left:0;top:0">Start</button>`);
        return;
    }
    if (req.url === "/favicon.ico") { res.writeHead(204).end(); return; }
    if (!resources.has(req.url)) { console.warn("missing", req.url); res.writeHead(404).end(); return; }
    const [file, type] = resources.get(req.url);
    res.writeHead(200, {"Content-Type":type,"Cache-Control":"private,max-age=3600"});
    fs.createReadStream(file).pipe(res);
});

async function sample(page, fps, language, audio, canvas, route) {
    const [error, result] = await page.evaluate(async ({request, data}) => {
        const go = new Go();
        const read = async item => new Uint8Array(await (await fetch("/"+item.path)).arrayBuffer());
        const files = {};
        for (const item of data.files) files[item.path] = await read(item);
        globalThis.storyRequest = {request, files, manifest:await read(data.manifest)};
        const {instance} = await WebAssembly.instantiateStreaming(fetch("/runner.wasm"), go.importObject);
        try { await go.run(instance); }
        finally {
            go._scheduledTimeouts?.forEach(timer => clearTimeout(timer));
            go._scheduledTimeouts?.clear();
        }
        await aegoAudioContext.close();
        await new Promise(resolve => setTimeout(resolve, 100));
        return [globalThis.storyError, globalThis.storyResult];
    }, {request: JSON.stringify({Trace:trace,FPS:fps,Language:language,Audio:audio,Route:route}), data});
    if (error || !result) throw new Error(error || "missing replay result");
    const obs = JSON.parse(result);
    assert.equal(obs.OS, "js");
    assert.equal(obs.Arch, "wasm");
    assert.equal(obs.Renderer === "Canvas 2D", canvas);
    assert.ok(obs.Instances > 0);
    assert.equal(obs.Language, language);
    if (crew) {
        assert.equal(obs.Route, route);
        assert.equal(obs.Joined, true);
        assert.equal(obs.Handover, route !== "reject");
        return obs;
    }
    assert.equal(obs.FPS, fps);
    assert.equal(obs.Audio, audio);
    assert.ok(obs.Blocks > 0 && (obs.Peak > 0) === audio);
    assert.equal(obs.TapeHash, hash);
    assert.deepEqual(obs.Trace, trace);
    return obs;
}

fs.mkdirSync(output,{recursive:true});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
try {
    for (const name of ["chromium","firefox"]) {
        const browser = name === "firefox" ?
            await firefox.launch({firefoxUserPrefs:{"media.volume_scale":"0.0","webgl.force-enabled":true}}) :
            await chromium.launch({executablePath:process.env.CHROMIUM || "/usr/bin/chromium",args:["--mute-audio","--enable-unsafe-swiftshader","--use-angle=swiftshader"]});
        try {
            for (const canvas of [false,true]) {
                const renderer = canvas ? "canvas2d" : "webgl2";
                const page = await browser.newPage({viewport:{width:480,height:270}});
                const errors = [];
                page.on("pageerror", e=>errors.push(e.stack || e.message));
                page.on("console", m=>{ if (m.type()==="error" || m.text().startsWith("panic:")) console.error(m.text()); });
                if (canvas) await page.addInitScript(()=>{
                    const get=HTMLCanvasElement.prototype.getContext;
                    HTMLCanvasElement.prototype.getContext=function(name,...args){
                        return name==="webgl2" ? null : get.call(this,name,...args);
                    };
                });
                for (const {fps,language,audio,route} of cases) {
                    const id = [name,renderer,language,route ?? (fps+"-"+(audio ? "audio" : "silent"))].join("-");
                    console.log("Starting",id);
                    await page.goto("http://127.0.0.1:"+server.address().port);
                    await page.getByRole("button").click();
                    await page.waitForFunction(()=>globalThis.aegoAudioContext?.state==="running");
                    let timeout;
                    try {
                        const deadline = new Promise((_, reject)=>{ timeout=setTimeout(()=>reject(new Error("timeout "+id)),420000); });
                        const obs = await Promise.race([sample(page,fps,language,audio,canvas,route),deadline]);
                        assert.deepEqual(errors,[]);
                        fs.writeFileSync(path.join(output,id+".json"),JSON.stringify({browser:name, version:browser.version(), renderer, ...obs}));
                        console.log("PASS",id,obs.Renderer,obs.Frames,crew ? obs.State : obs.Blocks,crew ? obs.RewardCount : obs.Peak);
                    } finally { clearTimeout(timeout); }
                }
                await page.close();
            }
        } finally { await browser.close(); }
    }
} finally { server.close(); }
