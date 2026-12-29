import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import fs from "node:fs";
import path from "node:path";

import {install,openGame} from "./episode-offline.mjs";

const hash = raw => createHash("sha256").update(raw).digest("hex");

// Generate internally consistent worker and installer identities for a malformed catalog.
function badCatalog(dir,fault) {
    const worker = fs.readFileSync(path.join(dir,"offline/offline.js"),"utf8");
    const [,old] = worker.match(/^const revision = "(\w+)";/);
    const body = worker.slice(worker.indexOf("\n")+1);
    const files = JSON.parse(body.slice("const files = ".length,body.indexOf(";\n")));
    const file = files.find(f=>f.url.endsWith(".aepak"));
    if (fault==="paths") file.url = "../outside.aepak";
    else file.size = Number.MAX_SAFE_INTEGER;
    const data = "const files = "+JSON.stringify(files)+body.slice(body.indexOf(";\n"));
    const id = hash(data);
    return {
        "offline/offline.js":Buffer.from('const revision = "'+id+'";\n'+data),
        "offline.html":Buffer.from(fs.readFileSync(path.join(dir,"offline.html"),"utf8").replace(old,id)
            .replace(/data-catalog="\w+"/,'data-catalog="'+hash(JSON.stringify(files))+'"'))
    };
}

export async function testRejectedUpdate(ctx,setup,url,root,backend,transfer,layout,channel) {
    const current = path.join(root,"combined",layout);
    const candidate = path.join(root,"updated",layout);
    const files = JSON.parse(fs.readFileSync(path.join(current,"data/files.json")));
    const type = ctx.browser().browserType().name();
    channel.edition = "combined";
    const installed = await install(setup,url);
    const key = "aego-game:"+url+"offline/#"+installed;
    for (const cache of ["cold","warm"]) {
        for (const fault of ["project","code","paths","length","corrupt"]) {
            channel.edition = fault==="project"?"foreign":fault==="code"?"code":"updated";
            channel.requests.length = 0;
            channel.fault = fault;
            if (fault==="paths" || fault==="length") channel.replace = badCatalog(candidate,fault);
            try {
                await setup.goto(url+"offline.html");
                await setup.click("#install");
                await setup.waitForFunction(()=>!document.querySelector("#install").disabled || !document.querySelector("#play").hidden);
                assert.equal(await setup.locator("#play").isVisible(),false);
                const hint = await setup.locator("#status").innerText();
                assert.match(hint, fault==="project" || fault==="code" ? /different game|другая игра/ : /Could not save|Не удалось сохранить/);
                const reads = channel.requests.filter(req=>req.name.endsWith(".aepak"));
                if (fault==="corrupt") {
                    assert.ok(reads.length>0);
                    assert.equal(reads[0].status,transfer==="range"?206:200);
                    assert.ok(reads.every(req=>req.end<64*1048576));
                } else {
                    assert.equal(reads.length,0);
                }
                assert.deepEqual(await setup.evaluate(()=>caches.keys()),[key]);
                const active = await setup.evaluate(async()=>{
                    const reg = await navigator.serviceWorker.getRegistration("./offline/");
                    return new URL(reg.active.scriptURL).searchParams.get("v");
                });
                assert.equal(active,installed);
                channel.block(true);
                const game = await ctx.newPage();
                await openGame(game,url,backend,files);
                await game.close();
                const variant = ["web",type,backend,layout,cache,transfer,fault].join("/");
                console.log("rejection",variant,"checked");
            } finally {
                channel.block(false);
                delete channel.fault;
                delete channel.replace;
            }
        }
    }
}
