import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import {readFileSync} from "node:fs";
import path from "node:path";

const timeout = 60000;

export async function install(page,base) {
    await page.goto(base+"offline.html");
    await page.click("#install");
    return installationResult(page,base);
}

export async function installationResult(page,base) {
    await page.waitForFunction(()=>!document.querySelector("#play").hidden || !document.querySelector("#install").disabled,null,{timeout});
    assert.ok(await page.locator("#play").isVisible(),await page.locator("#status").innerText());
    const revision = await page.locator("html").getAttribute("data-revision");
    const {keys,previous} = await page.evaluate(async()=>{
        const reg = await navigator.serviceWorker.getRegistration("./offline/");
        return {keys:await caches.keys(),previous:new URL(reg.active.scriptURL).searchParams.get("previous")};
    });
    const prefix = "aego-game:"+base+"offline/#";
    assert.ok(keys.includes(prefix+revision));
    assert.ok(keys.filter(key=>key.startsWith(prefix)).every(key=>key===prefix+revision || previous && key===prefix+previous));
    return revision;
}

export async function openGame(page,base,backend,expected,recover=false) {
    const res = await page.goto(base+"offline/"+(recover?"last/":""),{timeout});
    assert.equal(res.status(),200,base);
    if (recover) {
        // Firefox drops fromServiceWorker on a redirect. Verify the final document with the server disconnected.
        assert.ok(await page.evaluate(()=>!!navigator.serviceWorker.controller));
        const html = readFileSync(path.join(expected.dir,"index.html"));
        assert.equal(res.headers().etag,'"'+createHash("sha256").update(html).digest("hex")+'"');
        assert.deepEqual(await res.body(),html);
    } else {
        assert.ok(res.fromServiceWorker(),base);
    }
    await page.waitForFunction(()=>globalThis.aegoGame?.frames()>=5 || document.querySelector("#error:not([hidden])"),null,{timeout});
    const state = await page.evaluate(async ()=>{
        const generation = await fetch("data/files.json?v="+document.documentElement.dataset.build).then(r=>r.json());
        return {error:document.querySelector("#error:not([hidden])")?.textContent,
            frames:globalThis.aegoGame?.frames(), generation:generation.generation,
            renderer:globalThis.aegoGame && JSON.parse(aegoGame.stats()).renderer};
    });
    assert.ok(!state.error && state.frames>=5 && state.renderer,JSON.stringify(state));
    assert.equal(state.generation,expected.generation);
    assert.equal(state.renderer==="Canvas 2D",backend==="canvas2d");
    if (!recover) await page.waitForFunction(async()=>{
        const worker = new URL(navigator.serviceWorker.controller.scriptURL);
        const scope = new URL(".",worker);
        const prefix = "aego-game:"+scope.href+"#";
        const cacheName = prefix+worker.searchParams.get("v");
        return !!await caches.match(new URL(".ready",scope),{cacheName});
    },null,{timeout:10000});
}

export async function readSlot(page) {
    return page.evaluate(()=>Object.entries(localStorage).find(([k])=>k.endsWith("/receiver.aesave"))?.[1]);
}

// Drive the real receiver button in the 704 × 396 safe area.
export async function tapSlot(page,x) {
    await page.bringToFront();
    const canvas = page.locator("#game");
    await canvas.focus();
    const box = await canvas.boundingBox();
    const scale = Math.min(box.width/704,box.height/396);
    const top = await page.evaluate(()=>parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--aego-ui-top")));
    await page.waitForFunction(()=>globalThis.aegoGame.frames()>=16);
    await page.mouse.click(box.x+box.width/2+(x-352)*scale,box.y+Math.max(top,(box.height-396*scale)/2)+40*scale);
}

export async function save(page) {
    await tapSlot(page,370);
    await page.waitForFunction(()=>Object.entries(localStorage).some(([k,v])=>k.endsWith("/receiver.aesave") && v.length>256),null,{timeout:12000});
    return readSlot(page);
}

export async function missingChapter(page,url,backend,saveData,transfer) {
    const file = "saves/receiver.aesave";
    await save(page);
    assert.notEqual(await page.evaluate(f=>aegoGame.userRead(f),file),saveData);
    assert.equal(await page.evaluate(([name,data])=>aegoGame.userWrite(name,data),[file,saveData]),null);
    const before = await readSlot(page);
    assert.ok(before?.length>256);
    const prefix = ["web",page.context().browser().browserType().name(),backend,url.split("/").at(-2)].join("/");
    for (const cache of ["cold","warm"]) {
        await page.goto(url.replace("/combined/","/base/"));
        await page.waitForFunction(()=>globalThis.aegoGame?.frames()>=5 || document.querySelector("#error:not([hidden])"),null,{timeout});
        assert.equal(await page.locator("#error").isVisible(),false);
        assert.equal(await page.evaluate(()=>JSON.parse(aegoGame.stats()).renderer==="Canvas 2D"),backend==="canvas2d");
        assert.equal(await page.evaluate(f=>aegoGame.userRead(f),file),saveData);
        for (const x of [506,370]) {
            await tapSlot(page,x);
            const alert = page.locator("#save-recovery");
            await alert.waitFor({state:"visible",timeout:12000});
            assert.match(await alert.innerText(),backend==="canvas2d"?/Сохранение не изменилось/:/Your save is unchanged/);
            assert.equal(await readSlot(page),before);
            await alert.locator("button").click();
            await alert.waitFor({state:"hidden"});
            assert.equal(await page.evaluate(()=>document.activeElement.id),"game");
        }
        console.log("chapter",[prefix,cache,transfer,"missing-chapter"].join("/"),"checked");
    }
    return before;
}

export async function loadChapter(page,slot) {
    assert.equal(await readSlot(page),slot);
    const loaded = page.waitForEvent("console",{
        predicate:msg=>msg.text().includes("[save] game loaded slot=receiver"), timeout:15000,
    });
    await Promise.all([loaded,tapSlot(page,506)]);
    const frame = await page.evaluate(()=>aegoGame.frames());
    await page.waitForFunction(at=>aegoGame.frames()>at+2,frame,{timeout});
    assert.equal(await page.locator("#save-recovery").isVisible(),false);
    assert.equal(await readSlot(page),slot);
}

async function headers(page,expected,transfer) {
    const bytes = await page.evaluate(async ({paths,transfer})=>{
        const out = {};
        for (const path of paths) {
            const range = transfer==="range";
            const res = await fetch("data/"+path,range?{headers:{Range:"bytes=0-83"}}:{});
            if (res.status!==(range?206:200)) throw Error("archive status "+res.status);
            const data = new Uint8Array(await res.arrayBuffer());
            if (range && data.length!==84) throw Error("wrong range size");
            out[path] = [...data.subarray(0,84)];
        }
        return out;
    },{paths:Object.keys(expected.headers),transfer});
    assert.deepEqual(bytes,expected.headers);
}

export async function offlineEpisode(ctx,base,backend,ref,transfer,slot,blockNetwork) {
    const setup = await ctx.newPage();
    const second = await ctx.newPage();
    let active = await ctx.newPage();
    // A progress message from the first tab must not move the button under the second pointer.
    await second.goto(base+"offline.html");
    const button = second.locator("#install");
    const position = await button.boundingBox();
    const hint = await second.locator("#status").innerText();
    await second.evaluate(()=>navigator.serviceWorker.addEventListener("message",event=>{
        if (event.data?.received) globalThis.peerProgress = true;
    }));
    await button.hover();
    await second.mouse.down();
    const first = install(setup,base);
    await second.waitForFunction(()=>globalThis.peerProgress,null,{timeout});
    assert.equal(await second.locator("#status").innerText(),hint);
    assert.deepEqual(await button.boundingBox(),position);
    await second.mouse.up();
    const [id,other] = await Promise.all([first,installationResult(second,base)]);
    assert.equal(id,other);
    blockNetwork(true);
    try {
        await openGame(active,base,backend,ref);

        const prefix = "web/"+ctx.browser().browserType().name()+"/"+backend+"/"+base.split("/").at(-2);
        for (const cache of ["cold","warm"]) {
            const peer = await ctx.newPage();
            await openGame(peer,base,backend,ref);
            const variant = prefix+"/"+cache+"/"+transfer+"/";
            await Promise.all([headers(active,ref,transfer),headers(peer,ref,transfer)]);
            assert.equal(await readSlot(active),slot);
            assert.equal(await readSlot(peer),slot);
            console.log("chapter",variant+"two-tabs","checked");
            await peer.close();
            await loadChapter(active,slot);
            console.log("chapter",variant+"offline-start","checked");
            await active.close();
            assert.equal(await setup.evaluate(async()=> {
                const names=await caches.keys();
                return names.length===1 && caches.delete(names[0]);
            }),true);
            const empty = await ctx.newPage();
            const absent = await empty.goto(base+"offline/");
            assert.equal(absent.status(),503);
            assert.match(await empty.locator("body").innerText(),/offline\.html/);
            assert.equal(await readSlot(empty),slot);
            await empty.close();
            blockNetwork(false);
            assert.equal(await install(setup,base),id);
            blockNetwork(true);
            const repaired = await ctx.newPage();
            await openGame(repaired,base,backend,ref);
            assert.equal(await readSlot(repaired),slot);
            console.log("chapter",variant+"clear","checked");
            active = repaired;
        }
    } finally {
        blockNetwork(false);
    }
}
