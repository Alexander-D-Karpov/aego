// Run a Last Signal recording or the two-player routes on packaged browser data.
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { createHash } from "node:crypto";
const { chromium, firefox } = await import(process.env.PLAYWRIGHT_MODULE ?? "playwright-core");
const [dir, wasm, tape, output] = process.argv.slice(2);
const display = tape === "--display";
const crew = tape === "--crew" || display;
const movie = tape === "--movie";
const trace = crew || movie ? undefined : JSON.parse(fs.readFileSync(tape, "utf8"));
const hash = crew || movie ? undefined : createHash("sha256").update(Buffer.from(trace.Tape, "base64")).digest("hex");
const cases = [];
for (const language of ["en","ru"]) {
    if (movie) {
        if (language === "en") cases.push({language, route:"clock", fps:30, audio:true});
    } else if (display) {
        if (language === "en") cases.push({language,route:"display",fps:60,audio:true});
    } else if (crew) {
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

async function sample(page, fps, language, audio, canvas, route, id) {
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
    }, {request: JSON.stringify({Trace:trace,FPS:fps,Language:language,Audio:audio,Movie:movie,Route:movie ? undefined : route}), data});
    if (error || !result) throw new Error(error || "missing replay result");
    const obs = JSON.parse(result);
    assert.equal(obs.OS, "js");
    assert.equal(obs.Arch, "wasm");
    assert.equal(obs.Renderer === "Canvas 2D", canvas);
    assert.ok(obs.Instances > 0);
    if (!movie) assert.equal(obs.Language, language);
    if (movie) {
        assert.equal(obs.Frames,300);
        assert.deepEqual(obs.Pulses,[48000,240000,432000]);
        const data = await page.evaluate(()=>{
            const b = globalThis.clockMovie;
            if (!b?.length || b.length > 8*1024*1024) throw Error("invalid clock recording size");
            const parts=[];
            for (let i=0;i<b.length;i+=24576) parts.push(btoa(String.fromCharCode(...b.subarray(i,i+24576))));
            return parts.join("");
        });
        const bytes = Buffer.from(data,"base64");
        assert.equal(createHash("sha256").update(bytes).digest("hex"),obs.SHA256);
        fs.writeFileSync(path.join(output,id+".mkv"),bytes,{flag:"wx"});
        return obs;
    }
    if (display) {
        assert.equal(obs.Screens.length,3);
        for (let i=0;i<3;i++) {
            fs.writeFileSync(path.join(output,id+"-"+obs.Displays[i].Mode+".png"),Buffer.from(obs.Screens[i],"base64"),{flag:"wx"});
        }
        delete obs.Screens;
        assert.deepEqual(obs.Displays.map(d=>d.Mode), ["shared","horizontal","vertical"]);
        assert.equal(obs.State,"Completed");
    }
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
                const page = await browser.newPage({viewport:display ? {width:645,height:387} : {width:480,height:270},deviceScaleFactor:display ? 2 : 1});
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
                        const obs = await Promise.race([sample(page,fps,language,audio,canvas,route,id),deadline]);
                        assert.deepEqual(errors,[]);
                        fs.writeFileSync(path.join(output,id+".json"),JSON.stringify({browser:name, version:browser.version(), renderer, ...obs}));
                        console.log("PASS",id,obs.Renderer,obs.Frames,movie ? obs.Samples : crew ? obs.State : obs.Blocks,movie ? obs.SHA256 : crew ? obs.RewardCount : obs.Peak);
                    } finally { clearTimeout(timeout); }
                }
                await page.close();
            }
        } finally { await browser.close(); }
    }
} finally { server.close(); }
