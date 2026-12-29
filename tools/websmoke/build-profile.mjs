import assert from "node:assert/strict";
import {players} from "./players.mjs";

const [base,game,mode,scenario,appID,scene,sizes,replay] = process.argv.slice(2);
const timeout = 45000;

async function start(ctx,backend,profile) {
    const page = await ctx.newPage();
    const errors = [],logs = [];
    page.on("pageerror",err=>errors.push(err.message));
    page.on("console",message=>logs.push(message.text()));
    if (scenario==="reward") {
        assert.ok(replay);
        await page.addInitScript(data=>{globalThis.aegoReplay=data;},replay);
    }
    await page.goto(base+"?bench=1&profile="+profile+(scenario==="reward"?"&seed=73":""));
    await page.waitForFunction(()=>globalThis.aegoGame?.frames()>=6 || document.querySelector("#error:not([hidden])"),null,{timeout});
    const failure = await page.evaluate(()=>document.querySelector("#error:not([hidden])")?.textContent);
    assert.equal(failure,undefined,failure);
    const result = await page.evaluate(profile=>{
        const stats = JSON.parse(aegoGame.stats());
        const name = "profile-check.txt";
        const missing = aegoGame.userRead(name);
        const err = aegoGame.userWrite(name,profile);
        return {renderer:stats.renderer,scene:stats.sceneID,frames:aegoGame.frames(),missing,err,
            current:aegoGame.userRead(name),keys:Object.keys(localStorage).filter(k=>k.endsWith("/"+name))};
    },profile);
    assert.ok(result.renderer && result.frames>=6);
    assert.equal(result.renderer==="Canvas 2D",backend==="canvas2d");
    assert.equal(result.scene,scene);
    assert.equal(result.missing,null);
    assert.equal(result.err,null);
    assert.equal(result.current,profile);
    assert.ok(result.keys.includes("aego:/local/aego/"+appID+"/profiles/"+profile+"/profile-check.txt"),result.keys.join(","));
    assert.ok(logs.some(msg=>msg.includes("game started") && msg.includes("profile="+mode+" ")),logs.join("\n").slice(-1200));
    if (scenario==="reward") {
        await page.waitForFunction(()=>JSON.parse(aegoGame.stats()).ticks>=60,null,{timeout});
        const samples = logs.filter(m=>m.includes("Reward tick="));
        for (const line of ["tick=11 coins=7 grants=0 x=0","tick=12 coins=12 grants=1 x=2","tick=60 coins=12 grants=1 x=2"]) {
            assert.equal(samples.filter(m=>m.includes("Reward "+line)).length,1,logs.join("\n").slice(-1200));
        }
    }
    if (scenario==="application") {
        assert.ok(logs.some(msg=>msg.includes("game started") && msg.includes("version=2.3.4 ") && msg.includes("app=org.example.preview ")));
        assert.ok(logs.some(msg=>msg.includes("Loaded preferences ru 0.65")),logs.join("\n").slice(-900));
        const icon = await page.locator('link[rel="icon"]').getAttribute("href");
        assert.equal(icon,"favicon.png");
        assert.ok(await page.evaluate(async url=>{
            const img = new Image();
            img.src = url;
            await img.decode();
            return img.width===64 && img.height===64;
        },icon));
    }
    if (scenario==="full" || scenario==="reduced") {
        for (const choice of ["supply -> Supply","absent -> Backup"]) {
            assert.equal(logs.filter(msg=>msg.includes("Selected "+choice)).length,1,logs.join("\n").slice(-900));
        }
    }
    if (scenario==="profile" && mode==="development") {
        const screens = JSON.parse(sizes);
        assert.deepEqual(screens.map(s=>[s.width,s.height]),[[360,800],[800,360]]);
        for (const {width,height} of screens) {
            const before = await page.evaluate(()=>aegoGame.frames());
            await page.setViewportSize({width,height});
            await page.waitForFunction(n=>aegoGame.frames()>=n+4,before,{timeout});
            const box = await page.locator("#game").boundingBox();
            assert.deepEqual(box,{x:0,y:0,width,height});
        }
        assert.equal(await page.evaluate(()=>JSON.parse(aegoGame.stats()).sceneID),scene);
    }
    assert.deepEqual(errors,[]);
    await page.close();
}

async function rejectDebug(ctx) {
    const page = await ctx.newPage();
    await page.goto(base+"?debug=1");
    await page.locator("#error").waitFor({timeout});
    assert.match(await page.locator("#error").innerText(),/debug mode requires/);
    assert.equal(await page.evaluate(()=>!!globalThis.aegoGame),false);
    await page.close();
}

for (const {type,options,key,backend} of players()) {
    const browser = await type.launch(options);
    const prefix = [game,"web",key,mode].join("/");
    try {
        const ctx = await browser.newContext({viewport:{width:860,height:540}});
        console.log(key,browser.version());
        if (scenario==="diagnostics") {
            const {checkReports} = await import("./diagnostic-report.mjs");
            await checkReports(ctx,base,key,backend);
        } else if (scenario==="legacy") {
            for (const profile of ["development","release"]) {
                await start(ctx,backend,profile);
                console.log("legacy",prefix+"/"+profile,"checked");
            }
        } else {
            await start(ctx,backend,"playtest");
            if (mode==="release") await rejectDebug(ctx);
            console.log(scenario,prefix,"checked");
        }
        await ctx.close();
    } finally {await browser.close();}
}
