import assert from "node:assert/strict";
import {isDeepStrictEqual} from "node:util";
import {checkTryNavigation} from "./try-navigation.mjs";

function matches(actual, wanted, tolerance) {
    if (tolerance && Array.isArray(actual))
        return Array.isArray(wanted) && actual.length === wanted.length &&
            actual.every((value,i)=>matches(value,wanted[i],tolerance));
    if (tolerance && typeof actual==="number" && typeof wanted==="number")
        return Math.abs(actual-wanted)<=tolerance;
    return isDeepStrictEqual(actual,wanted);
}

async function run(page, block, action, index, original) {
    const panel = block.locator(".try-experiment");
    await panel.locator("select").selectOption({index});
    await panel.locator(".try-run").click();
    await page.waitForFunction(()=>{
        const panel = document.querySelector(".try.active .try-experiment");
        const output = panel.querySelector("output");
        if (output.classList.contains("error")) throw Error(output.textContent);
        return !!output.querySelector(".try-reading") && !panel.querySelector("select").disabled;
    },null,{timeout:120000});
    const readings = await panel.locator(".try-reading").evaluateAll(rows=>rows.map(row=>{
        const [label,before,after] = row.children;
        return [label.title,JSON.parse(before.title),JSON.parse(after.title)];
    }));
    assert.equal(readings.length,action.expected.length);
    for (const [i,expect] of action.expected.entries()) {
        const [name,before,after] = readings[i];
        assert.equal(name,expect.observable);
        assert.ok(matches(after,expect.equals,expect.tolerance),
            name+" got "+JSON.stringify(after)+", expected "+JSON.stringify(expect.equals));
        if (expect.changes) assert.ok(!matches(before,after,expect.tolerance),name+" stayed unchanged");
    }
    await block.locator(".try-reset").click();
    assert.equal(await panel.locator("output").textContent(),"");
    assert.ok(await page.evaluate(text=>JSON.parse(aegoDocs.call("text","{}")).text===text,original),"Reset changed the document");
    return readings;
}

export async function checkCatalog(ctx, key, lang, origin, build, entry, width) {
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror",e=>errors.push(e.message));
    const {ID,Demo} = entry;
    const url = origin+(lang==="ru"?"/ru":"")+"/ref/"+encodeURIComponent(ID)+".html";
    const block = page.locator('.try[data-select="'+ID+'"]');
    try {
        await page.setViewportSize({width,height:900});
        await checkTryNavigation(page,await page.goto(url),build);
        assert.equal(await page.locator("html").getAttribute("lang"),lang);
        const source = await block.evaluate(b=>({
            demo:b.dataset.demoId, scene:b.dataset.scene, code:b.dataset.code, artifacts:b.dataset.artifacts,
            prefabs:JSON.parse(b.dataset.prefabs||"{}"),
            actions:Array.from(b.querySelectorAll(".try-experiment option"),o=>o.dataset.action),
        }));
        assert.deepEqual(source,{demo:Demo.demoID,scene:entry.Try,code:entry.TryCode||"",artifacts:entry.TryArtifacts||"",
            prefabs:entry.TryPrefabs||{},actions:Demo.actions.map(a=>a.id)});
        await block.locator(".try-stage").scrollIntoViewIfNeeded();
        await block.evaluate(b=>{if (b.dataset.state==="idle") b.querySelector(".try-start").click();});
        await page.waitForFunction(()=>{
            const b = document.querySelector(".try[data-select]");
            if (b.dataset.state==="failed") throw Error(b.querySelector(".try-status").textContent);
            return b.dataset.state==="running";
        },null,{timeout:90000});
        assert.equal(await block.locator("canvas").getAttribute("data-aego-renderer"),key.split("/")[1]);
        assert.ok(await block.evaluate(b=>b.scrollWidth<=b.clientWidth+1),"horizontal overflow at "+width);
        const original = await page.evaluate(()=>JSON.parse(aegoDocs.call("text","{}")).text);
        assert.ok(original);
        for (const [index,action] of Demo.actions.entries()) {
            const id = "web/"+key+"/"+lang+"/browser/"+ID+"/"+action.id;
            try {
                const readings = await run(page, block, action, index, original);
                assert.deepEqual(errors,[]);
                console.log("readings",id,JSON.stringify(readings));
            } catch (e) {
                throw Error(id+" "+e.message,{cause:e});
            }
        }
    } finally {
        await page.close();
    }
}
