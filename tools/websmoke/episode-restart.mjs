import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {createHash} from "node:crypto";

import {install,openGame,readSlot,loadChapter} from "./episode-offline.mjs";
import {edition} from "./episode-update.mjs";

// Stop after the last checked file but before the inventory commits. The release worker has no test switch.
function verificationStop(next) {
    const worker = fs.readFileSync(path.join(next.dir,"offline/offline.js"),"utf8");
    const put = "await cache.put(inventory,";
    assert.equal(worker.split(put).length,2);
    const script = worker.slice(worker.indexOf("\n")+1).replace(put,
        'await fetch(new URL("../verify-stop",scope));\n'+put);
    const id = createHash("sha256").update(script).digest("hex");
    return {
        revision:id,
        files:{
            "offline/offline.js":'const revision = "'+id+'";\n'+script,
            "offline.html":fs.readFileSync(path.join(next.dir,"offline.html"),"utf8").replace(next.revision,id)
        }
    };
}

function intercept(point,stop) {
    let wake;
    const reached = new Promise(resolve=>{wake=resolve;});
    return {
        reached,edition:"combined",blocked:false,paused:true,
        serve(req,res,name) {
            if (this.blocked) {
                req.socket.destroy();
                return true;
            }
            if (this.edition!=="updated") return false;
            if (this.paused && (point==="download" && name.endsWith(".aepak") || name==="verify-stop")) {
                wake();
                return true;
            }
            if (name==="verify-stop") {
                res.writeHead(204).end();
                return true;
            }
            const source = stop?.files[name];
            if (!source) return false;
            res.writeHead(200,{"Content-Type":name.endsWith(".js")?"text/javascript":"text/html","Cache-Control":"no-store"}).end(source);
            return true;
        }
    };
}

async function halt(ctx,url,server,point,previous,next,backend,slot) {
    const setup = await ctx.newPage();
    assert.equal(await install(setup,url),previous.revision);
    const game = await ctx.newPage();
    await openGame(game,url,backend,previous);
    assert.equal(await game.evaluate(data=>aegoGame.userWrite("saves/receiver.aesave",data),slot),null);
    const saved = await readSlot(game);
    assert.ok(saved?.length>256);
    server.edition = "updated";
    await setup.goto(url+"offline.html");
    assert.equal(await setup.locator("html").getAttribute("data-revision"),next.revision);
    await setup.click("#install");
    if (point==="download" || point==="verify") {
        let timer;
        try {
            await Promise.race([server.reached,new Promise((_,reject)=>{
                timer=setTimeout(()=>reject(Error("did not reach "+point)),20000);
            })]);
        } finally {clearTimeout(timer);}
        const names = await setup.evaluate(async id=>{
            const name = "aego-game:"+new URL("offline/",location.href).href+"#"+id;
            const cache = await caches.open(name);
            const list = await cache.keys();
            return list.map(item=>new URL(item.url).pathname.split("/").pop());
        },next.revision);
        assert.ok(names.includes("index.html") && !names.includes(".inventory"),names.join(","));
        if (point==="verify") assert.ok(names.some(name=>name.endsWith(".aepak")));
    } else {
        await setup.waitForFunction(()=>/Close the previous|Закройте вкладки/.test(document.getElementById("status").textContent));
        if (point==="trial") {
            await game.close();
            await setup.locator("#play").waitFor();
            const trial = await ctx.newPage();
            await trial.addInitScript(()=>{
                const instantiate = WebAssembly.instantiate;
                WebAssembly.instantiate = (data,...args)=>{
                    if (data.byteLength>10000000) throw Error("trial interrupted");
                    return instantiate(data,...args);
                };
            });
            await trial.goto(url+"offline/");
            await trial.locator("#previous").waitFor();
            assert.equal(await trial.locator("#previous").getAttribute("href"),"last/");
            assert.match(await trial.locator("#error").innerText(),/trial interrupted/);
        }
    }
    return saved;
}

async function resume(ctx,url,server,point,previous,next,backend,saved,channel) {
    server.paused=false;
    server.blocked=true;
    const game = await ctx.newPage();
    await openGame(game,url,backend,previous,true);
    const installed = await game.evaluate(()=>new URL(navigator.serviceWorker.controller.scriptURL).searchParams.get("v"));
    const staged = installed===previous.revision;
    assert.equal(installed,staged?previous.revision:next.revision);
    assert.equal(game.url(),url+"offline/"+(staged?"":"previous/"));
    if (point==="download" || point==="verify") assert.ok(staged,"incomplete installation activated");
    if (point==="trial") assert.ok(!staged,"lost an activated trial");
    await loadChapter(game,saved);
    await game.close();
    if (staged) {
        const setup = await ctx.newPage();
        server.blocked=false;
        const at = channel.requests.length;
        assert.equal(await install(setup,url),next.revision);
        const names = channel.requests.slice(at).map(r=>r.name);
        assert.ok(!names.includes("index.html"),"re-downloaded a verified file");
        if (point!=="download") assert.ok(!names.some(n=>n.endsWith(".aepak")));
        else assert.ok(names.some(n=>n.endsWith(".aepak")));
        await setup.close();
        server.blocked=true;
    }
    const updated = await ctx.newPage();
    await openGame(updated,url,backend,next);
    await loadChapter(updated,saved);
    await updated.waitForFunction(async()=> (await fetch("previous/")).status===503,null,{timeout:10000});
    assert.equal(await updated.evaluate(async()=>(await fetch("last/")).url),url+"offline/");
    await updated.close();
}

export async function testRestart(type,options,backend,root,base,channel) {
    for (const layout of ["single","multiple"]) {
        const previous = edition(root,layout,"combined");
        const next = edition(root,layout,"updated");
        for (const transfer of ["range","full"]) {
            const profile = fs.mkdtempSync(path.join(os.tmpdir(),"aego-web-restart-"));
            const config = {...options,locale:backend==="canvas2d"?"ru-RU":"en-US",viewport:{width:860,height:540}};
            const launch = ()=>type.launchPersistentContext(profile,config);
            let ctx;
            try {
                ctx = await launch();
                console.log(type.name()+"/"+backend,ctx.browser().version(),layout,transfer);
                for (const point of ["download","verify","switch","trial"]) {
                    const stop = point==="verify"?verificationStop(next):null;
                    const candidate = stop?{...next,revision:stop.revision}:next;
                    const route = base+point+"/"+transfer+"/channel/"+layout+"/";
                    for (const cache of ["cold","warm"]) {
                        const server = intercept(point,stop);
                        channel.restarts.set(point,server);
                        const saved = await halt(ctx,route,server,point,previous,candidate,backend,
                            fs.readFileSync(path.join(root,"night.aesave"),"utf8"));
                        await ctx.close();
                        ctx = await launch();
                        await resume(ctx,route,server,point,previous,candidate,backend,saved,channel);
                        console.log("restart",["web",type.name(),backend,layout,cache,transfer,point].join("/"),"checked");
                    }
                }
            } finally {
                await ctx?.close();
                channel.restarts.clear();
                fs.rmSync(profile,{recursive:true,force:true});
            }
        }
    }
}
