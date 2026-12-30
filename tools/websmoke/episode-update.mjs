import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import fs from "node:fs";
import path from "node:path";

import {install,installationResult,openGame,loadChapter,readSlot,tapSlot} from "./episode-offline.mjs";

const digest = bytes => createHash("sha256").update(bytes).digest("hex");
const timeout = 60000;

export function edition(root,layout,name) {
    const dir = path.join(root,name,layout);
    const data = file => fs.readFileSync(path.join(dir,"data",file));
    const files = JSON.parse(data("files.json"));
    const manifest = data(files.manifest.path).toString();
    for (const id of [1,2,3]) {
        assert.equal(manifest.includes('asset "16ea000000000000000000000000000'+id+'"'),name!=="base");
    }
    const build = fs.readFileSync(path.join(dir,"index.html"),"utf8").match(/data-build="(\w+)"/)[1];
    const worker = fs.readFileSync(path.join(dir,"offline/offline.js"),"utf8");
    const revision = worker.match(/^const revision = "(\w+)";/)[1];
    return {name,dir,build,filesManifest:files.manifest,files:files.files,generation:files.generation,revision,data};
}

async function play(ctx,url,backend,edition,channel) {
    const game = await ctx.newPage();
    channel.block(true);
    try {
        await openGame(game,url,backend,edition);
        return game;
    } finally {
        channel.block(false);
    }
}

function signal() {
    let resolve;
    const promise = new Promise(done=>{resolve=done;});
    return {promise,resolve};
}

async function queue(setup,to,channel,variant,transfer) {
    const archive = to.files[0];
    const source = fs.readFileSync("app/export/web/delivery.js","utf8");
    assert.ok(fs.readFileSync(path.join(to.dir,"loader.js"),"utf8").includes(source));
    await setup.addScriptTag({content:source});
    const before = channel.requests.length;
    const arrived = signal();
    const gate = signal();
    let timer;
    channel.hold = () => { arrived.resolve(); return gate.promise; };
    try {
        await setup.evaluate(({file,generation})=>{
            const reader = aegoDelivery("",()=>{}).archiveReader(file,generation);
            const controller = new AbortController();
            const first = reader.read(0,128,controller.signal).then(()=>"unexpected",e=>e.name);
            globalThis.pendingRead = {reader,controller,first};
        },{file:archive,generation:to.generation});
        await Promise.race([arrived.promise,new Promise((_,reject)=>{
            timer = setTimeout(()=>reject(Error("archive read did not start")),10000);
        })]);
        const status = await setup.evaluate(async()=>{
            const req = globalThis.pendingRead;
            req.second = req.reader.read(0,128);
            req.controller.abort();
            return await req.first;
        });
        assert.equal(status,"AbortError");
        gate.resolve();
        const bytes = await setup.evaluate(async()=>[...await pendingRead.second]);
        assert.deepEqual(bytes,[...to.data(archive.path).subarray(0,128)]);
        const reads = channel.requests.slice(before).filter(r=>r.name==="data/"+archive.path);
        assert.equal(reads.length,1);
        assert.equal(reads[0].status,transfer==="range"?206:200);
        console.log("queue",variant+"cancel-one","checked");
        console.log("queue",variant+"shared","checked");
    } finally {
        clearTimeout(timer);
        gate.resolve();
        delete channel.hold;
    }
}

export function progressSteps(messages) {
    const steps = messages.map(m => m.received);
    assert.ok(steps.length > 2 && steps.every((n, i) => !messages[i].error &&
        Number.isSafeInteger(n) && n > 0 && (!i || n > steps[i - 1])), JSON.stringify(messages));
    return steps;
}

async function startUpdate(setup,url,to,channel) {
    channel.edition = to.name;
    channel.requests.length = 0;
    await setup.goto(url+"offline.html");
    assert.equal(await setup.locator("html").getAttribute("data-revision"),to.revision);
    await setup.evaluate(()=>{
        globalThis.progressLog = [];
        navigator.serviceWorker.addEventListener("message",event=>{
            if (event.origin === location.origin && event.data?.revision === document.documentElement.dataset.revision)
                progressLog.push({worker:event.source, data:event.data});
        });
    });
    await setup.click("#install");
    await setup.waitForFunction(()=>/Close the previous|Закройте вкладки/.test(document.querySelector("#status").textContent)
        || !document.querySelector("#install").disabled || !document.querySelector("#play").hidden,null,{timeout});
    const hint = await setup.locator("#status").innerText();
    assert.match(hint,/Close the previous|Закройте вкладки/);
    // A replacement worker can use the same revision as a redundant one during rollback.
    await setup.evaluate(async () => {
        const reg = await navigator.serviceWorker.getRegistration("./offline/");
        const worker = reg?.waiting;
        if (!worker || new URL(worker.scriptURL).searchParams.get("v") !== document.documentElement.dataset.revision)
            throw Error("expected the selected version to be waiting for the old game to close");
        globalThis.updateMessages = () => progressLog.filter(m => m.worker === worker).map(m => m.data);
    });
    await setup.waitForFunction(() => updateMessages().some(m => m.error ||
        m.received === Number(document.documentElement.dataset.bytes)),null,{timeout});
    const messages = await setup.evaluate(() => updateMessages());
    const steps = progressSteps(messages);
    assert.equal(steps.at(-1),Number(await setup.locator("html").getAttribute("data-bytes")));
    assert.ok(!channel.requests.some(r=>r.name==="game.wasm"),"unchanged player downloaded again");
}

async function verifyInstalled(setup,url,to) {
    assert.equal(await installationResult(setup,url),to.revision);
    const hashes = {};
    for (const file of [to.filesManifest,...to.files]) {
        const hash = await setup.evaluate(async path=>{
            const scope = new URL("./offline/",location.href);
            const cacheName = "aego-game:"+scope.href+"#"+document.documentElement.dataset.revision;
            const res = await caches.match(new URL("offline/data/"+path,location.href),{cacheName});
            const raw = await res.arrayBuffer();
            const bytes = new Uint8Array(await crypto.subtle.digest("SHA-256",raw));
            return [...bytes].map(n=>n.toString(16).padStart(2,"0")).join("");
        },file===to.filesManifest ? file.path+"?v="+to.build : file.path);
        hashes[file.path] = hash;
        assert.equal(hash,digest(to.data(file.path)),file.path);
    }
    return hashes;
}

async function readVoice(game,voice,at,n) {
    const result = await game.evaluate(async ([index,at,n])=>{
        const reader = globalThis.testReaders[index];
        return [reader.generation,[...await reader.read(at,n)]];
    },[voice.index,voice.offset+at,n]);
    assert.equal(result[0],voice.generation);
    assert.ok(Buffer.from(result[1]).equals(voice.bytes.subarray(at,at+n)));
}

export async function testUpdate(ctx,setup,url,root,backend,transfer,layout,channel) {
    const [base,full,next] = ["base","combined","updated"].map(name=>edition(root,layout,name));
    const [index,offset,n] = JSON.parse(fs.readFileSync(path.join(root,"voice-"+layout+".json")));
    const voice = {index,offset,generation:full.generation,bytes:full.data(full.files[index].path).subarray(offset,offset+n)};
    const saveData = fs.readFileSync(path.join(root,"night.aesave"),"utf8");
    const type = ctx.browser().browserType().name();
    const cleanContext = await ctx.browser().newContext({locale:backend==="canvas2d"?"ru-RU":"en-US"});
    try {
        await runVersions(ctx,setup,url,backend,transfer,layout,channel,
            {type,base,full,next,voice,n,saveData},cleanContext);
    } finally {await cleanContext.close();}
}

async function runVersions(ctx,setup,url,backend,transfer,layout,channel,
    {type,base,full,next,voice,n,saveData},cleanContext) {
    const cleanSetup = await cleanContext.newPage();
    const cleanURL = url.replace("/channel/","/updated/");

    for (const cache of ["cold","warm"]) {
        const variant = ["web",type,backend,layout,cache,transfer,""].join("/");
        if (cache==="warm") {
            await cleanSetup.evaluate(async()=>{for (const key of await caches.keys()) await caches.delete(key);});
        }
        assert.equal(await install(cleanSetup,cleanURL),next.revision);
        const cleanHashes = await verifyInstalled(cleanSetup,cleanURL,next);
        console.log("update",variant+"full","checked");
        channel.edition = "base";
        channel.requests.length = 0;
        assert.equal(await install(setup,url),base.revision);
        if (cache==="cold") {
            const writer = await play(ctx,url,backend,base,channel);
            assert.equal(await writer.evaluate(data=>aegoGame.userWrite("saves/receiver.aesave",data),saveData),null);
            await writer.close();
        }
        const saved = await readSlot(setup);
        assert.ok(saved?.length>256);
        const old = await play(ctx,url,backend,base,channel);
        assert.equal(await old.evaluate(()=>aegoGame.userRead("saves/receiver.aesave")),saveData);
        await tapSlot(old,506);
        const alert = old.locator("#save-recovery");
        await alert.waitFor({state:"visible",timeout:12000});
        assert.equal(await readSlot(old),saved);
        assert.ok(!channel.requests.some(r=>r.edition!=="base"));
        console.log("chapter",variant+"offline","checked");
        await startUpdate(setup,url,full,channel);
        assert.equal(await readSlot(old),saved);
        await old.close();
        await verifyInstalled(setup,url,full);
        const active = await play(ctx,url,backend,full,channel);
        channel.block(true);
        try {
            await loadChapter(active,saved);
            await readVoice(active,voice,0,128);
        } finally {channel.block(false);}
        console.log("chapter",variant+"request","checked");
        channel.edition = next.name;
        await queue(setup,next,channel,variant,transfer);
        await startUpdate(setup,url,next,channel);
        const changes = channel.requests.filter(r=>r.name.endsWith(".aepak"));
        assert.ok(changes.length>0);
        const received = changes.reduce((sum,r)=>sum+r.end+1-r.start,0);
        const clean = next.files.reduce((sum,f)=>sum+f.size,0);
        assert.ok(changes.every(r=>r.status===(transfer==="range"?206:200)),JSON.stringify(changes));
        if (transfer==="range" || layout==="multiple") assert.ok(received<clean,received+" >= "+clean);
        channel.block(true);
        try {await readVoice(active,voice,128,n-128);} finally {channel.block(false);}
        assert.deepEqual(new Set(await setup.evaluate(()=>caches.keys())),new Set([full,next].map(e=>"aego-game:"+url+"offline/#"+e.revision)));
        await active.close();
        assert.deepEqual(await verifyInstalled(setup,url,next),cleanHashes);
        const updated = await play(ctx,url,backend,next,channel);
        const oldPath = full.files.find(a=>!next.files.some(b=>b.path===a.path)).path;
        assert.equal(await updated.evaluate(async path=>(await fetch("data/"+path)).status,oldPath),404);
        console.log("queue",variant+"reader","checked");
        console.log("update",variant+"image","checked");
        await startUpdate(setup,url,base,channel);
        await updated.close();
        await verifyInstalled(setup,url,base);
        const restored = await play(ctx,url,backend,base,channel);
        assert.equal(await readSlot(restored),saved);
        const removed = next.files.filter(a=>!base.files.some(b=>b.path===a.path));
        assert.ok(removed.length>0);
        for (const file of removed) {
            assert.equal(await restored.evaluate(async path=>(await fetch("data/"+path)).status,file.path),404);
        }
        await tapSlot(restored,506);
        await restored.locator("#save-recovery").waitFor({state:"visible",timeout:12000});
        await restored.close();
        console.log("update",variant+"delta","checked");
        console.log("patch",variant,received,"of",clean,"archive bytes");
    }
}
