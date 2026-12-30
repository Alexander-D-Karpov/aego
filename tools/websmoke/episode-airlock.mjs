import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import path from "node:path";
import {install, loadChapter, openGame, readSlot, tapSlot} from "./episode-offline.mjs";
import {edition} from "./episode-update.mjs";

const slot = "saves/receiver.aesave";

async function restore(ctx, url, backend, current, branch, original) {
    const game = await ctx.newPage();
    try {
        await openGame(game, url, backend, current);
        assert.equal(await game.evaluate(file => aegoGame.userRead(file), slot), original);
        await loadChapter(game, await readSlot(game));
        const saved = game.waitForEvent("console", {
            predicate: msg => msg.text().includes("[save] game saved slot=receiver"), timeout:15000,
        });
        await Promise.all([saved, tapSlot(game, 370)]);
        const data = await game.evaluate(file => aegoGame.userRead(file), slot);
        const fields = data.match(/\bglobal\s*\{([^}]+)\}/)?.[1];
        assert.ok(fields, "missing global save state");
        const sealed = branch==="seal";
        assert.match(fields, sealed ? /\bstatus="Sealed"/ : /\bstatus="Completed"/);
        assert.match(fields, sealed ? /\bcoins=7\b/ : /\bcoins=12\b/);
        assert.match(fields, sealed ? /\brewardCount=0\b/ : /\brewardCount=1\b/);
        assert.match(fields, sealed ? /\bgateOpen=false\b/ : /\bgateOpen=true\b/);
        if (!sealed) assert.match(fields, /\barrivals=1\b/);
        return data;
    } finally {
        await game.close();
    }
}

async function interrupt(setup, url, channel) {
    channel.edition = "interrupted";
    channel.fault = "interrupt";
    channel.requests.length = 0;
    try {
        await setup.goto(url+"offline.html");
        await setup.click("#install");
        await setup.waitForFunction(()=>!document.querySelector("#install").disabled || !document.querySelector("#play").hidden);
        assert.equal(await setup.locator("#play").isVisible(), false);
        assert.match(await setup.locator("#status").innerText(), /Could not save|Не удалось сохранить/);
        assert.ok(channel.requests.some(r=>r.name.endsWith(".aepak") && r.status===206 && r.end>r.start));
    } finally {
        delete channel.fault;
    }
}

export async function testAirlock(ctx, setup, url, root, backend, transfer, layout, channel) {
    const first = edition(root, layout, "combined");
    const second = edition(root, layout, "updated");
    const device = ctx.browser().browserType().name()+"/"+backend;
    assert.notEqual(first.revision, second.revision);
    for (const branch of ["open","seal"]) {
        let data = readFileSync(path.join(root, branch+".aesave"), "utf8");
        for (const [phase,current] of [["v1",first],["v2",second],["torn",second]]) {
            if (phase==="torn") await interrupt(setup, url, channel);
            else {
                channel.edition = current.name;
                assert.equal(await install(setup, url), current.revision);
            }
            channel.block(true);
            try {
                if (phase==="v1") {
                    const writer = await ctx.newPage();
                    await openGame(writer, url, backend, first);
                    assert.equal(await writer.evaluate(([file,text])=>aegoGame.userWrite(file,text),[slot,data]), null);
                    await writer.close();
                }
                data = await restore(ctx, url, backend, current, branch, data);
                console.log("delivery", device+"/"+branch+"/"+phase, "checked");
            } finally {
                channel.block(false);
            }
        }
    }
}
