import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import {players} from "./players.mjs";
import {verifyEditedArchive} from "./try-archive.mjs";
import {checkTryNavigation} from "./try-navigation.mjs";

import {checkCatalog} from "./try-catalog.mjs";

const site = path.resolve(process.argv[2]);
const downloads = process.argv[3]==="--catalog" ? null : path.resolve(process.argv[3]);
const catalog = downloads ? [] : JSON.parse(fs.readFileSync(path.join(site,"docs-registry.json"))).entries.filter(e=>e.Demo);
const requested = new Set(process.argv.slice(4));
const entries = catalog.filter(e=>!requested.size || requested.has(e.ID));
if (!downloads) assert.ok(entries.length && (!requested.size || entries.length===requested.size),"missing catalog entries");
const build = JSON.parse(fs.readFileSync(path.join(site, "docs-build.json"))).buildID;
const mime = {".html":"text/html", ".js":"text/javascript", ".css":"text/css", ".json":"application/json",
    ".wasm":"application/wasm", ".zip":"application/zip"};
const stats = {fresh:0, validated:0, story:0};
const station = "gameui.UIRoot";
const particle = "particles.ParticleSystem2D";

// Assemble two unmodified examples from the generated documentation at the same URL depth.
function article(dir, stale) {
    const first = fs.readFileSync(path.join(dir, station+".html"),"utf8");
    const html = fs.readFileSync(path.join(dir, particle+".html"),"utf8");
    function section(page) {
        const start = page.indexOf('<section class="try" ');
        assert.notEqual(start,-1);
        let depth = 0;
        for (const match of page.slice(start).matchAll(/<(\/?)section\b[^>]*>/g)) {
            depth += match[1] ? -1 : 1;
            if (!depth) return page.slice(start,start+match.index+match[0].length);
        }
        throw Error("missing closing section");
    }
    const page = first.replace(section(first), original=>original+section(html));
    return stale ? page.replace('name="aego-docs-build" content="'+build+'"','name="aego-docs-build" content="obsolete"') : page;
}

const server = http.createServer((req,res)=>{
    const url = new URL(req.url,"http://localhost");
    const file = path.resolve(site,"."+decodeURIComponent(url.pathname));
    if (!file.startsWith(site+path.sep)) return res.writeHead(404).end();
    if (url.pathname.endsWith("/story.wasm")) stats.story++;
    if (url.pathname.endsWith("/ref/workspace.html")) {
        const stale = url.searchParams.has("stale");
        res.setHeader("Cache-Control","private, no-cache");
        const etag = '"'+build+(stale?"-stale":"")+'"';
        res.setHeader("ETag",etag);
        if (req.headers["if-none-match"] === etag) {
            stats.validated++;
            return res.writeHead(304).end();
        }
        stats.fresh++;
        return res.writeHead(200,{"Content-Type":"text/html; charset=utf-8"}).end(article(path.dirname(file),stale));
    }
    if (!fs.statSync(file,{throwIfNoEntry:false})?.isFile()) return res.writeHead(404).end();
    res.setHeader("Content-Type",mime[path.extname(file)]??"application/octet-stream");
    if (url.searchParams.has("v")) res.setHeader("Cache-Control","private, max-age=3600, immutable");
    fs.createReadStream(file).pipe(res);
});

async function check(ctx, key, lang, backend) {
    const page = await ctx.newPage();
    const errors = [];
    page.on("pageerror", error=>errors.push(error.message));
    const url = "http://127.0.0.1:"+server.address().port+(lang==="ru"?"/ru":"")+"/ref/workspace.html";
    const block = name=>page.locator('.try[data-select="'+name+'"]');
    const call = async (method,payload={})=>{
        const result = await page.evaluate(([op,args])=>JSON.parse(aegoDocs.call(op,JSON.stringify(args))),[method,payload]);
        assert.ok(!result.error,result.error);
        return result;
    };
    const text = async ()=>(await call("text")).text;
    const mark = name=>console.log("workspace",key+"/"+lang+"/"+name,"checked");
    async function open(name) {
        const b = block(name);
        await b.locator(".try-stage").scrollIntoViewIfNeeded();
        await b.evaluate(el=>{if (el.dataset.state==="idle") el.querySelector(".try-start").click();});
        await page.waitForFunction(name=>{
            const b = document.querySelector('.try[data-select="'+name+'"]');
            if (b.dataset.state==="failed") throw Error(b.querySelector(".try-status").textContent);
            return b.dataset.state==="running";
        },name,{timeout:90000});
        assert.equal(await b.locator("canvas").getAttribute("data-aego-renderer"),backend);
        assert.equal(await page.locator(".try canvas").count(),1);
    }
    const game = block(station);
    const fresh = stats.fresh;
    await checkTryNavigation(page,await page.goto(url),build);
    assert.equal(stats.fresh, fresh+1);
    await open(station);
    const original = await text();
    mark("200");
    const hit = stats.validated;
    await checkTryNavigation(page,await page.reload(),build);
    assert.equal(stats.validated,hit+1);
    await open(station);
    assert.equal(await text(),original);
    mark("304");
    await call("set",{component:station,field:"Scale",value:1.125});
    const edited = await text();
    assert.ok(edited.includes("1.125") && edited!==original);
    await open(particle);
    const other = await text();
    assert.ok(other.includes(particle) && !other.includes(station));
    await call("set",{component:particle,field:"Rate",value:137});
    const second = await text();
    assert.notEqual(second,other);
    await open(station);
    assert.equal(await text(),edited);
    const {entry,scene}=await game.evaluate(b=>({entry:b.dataset.exampleEntry,scene:b.dataset.scene}));
    const dir = path.join(downloads,key,lang);
    fs.mkdirSync(dir,{recursive:true});
    for (const [file, selector, expected] of [["original",".try-project",scene],["current",".try-edited-project",edited]]) {
        const [zip] = await Promise.all([page.waitForEvent("download"),game.locator(selector).click()]);
        const archive = path.join(dir,file+".zip");
        await zip.saveAs(archive);
        const names = verifyEditedArchive(archive,entry,expected);
        for (const dep of ["project.aego","scripts/demo/main.aes","assets/console.aeui","assets/corners.png","assets/radio.aeloc"])
            assert.ok(names.includes(dep),dep);
        mark(file==="original"?"original":"edited");
    }
    await game.locator(".try-reset").click();
    assert.equal(await text(),original);
    await open(particle);
    assert.equal(await text(),second);
    await open(station);
    assert.equal(await text(),original);
    mark("two-blocks");
    mark("reset");
    for (const width of [320,390,1480]) {
        await page.setViewportSize({width,height:900});
        await game.locator(".try-stage").scrollIntoViewIfNeeded();
        const size = await game.locator(".try-stage").evaluate(stage=>{
            const {width,height} = getComputedStyle(stage);
            return {width,height};
        });
        if (width<400) {
            assert.equal(size.width,(width-32)+"px");
            assert.equal(size.height,"585px");
        }
        assert.ok(await game.evaluate(b=>b.scrollWidth <= b.clientWidth+1));
        await game.locator(".try-experiment .try-run").click();
        await page.waitForFunction(()=>{
            const p=document.querySelector('.try.active .try-experiment');
            const output=p.querySelector("output");
            if (output.classList.contains("error")) throw Error(output.textContent);
            return output.textContent.length>0 && !p.querySelector("select").disabled;
        },null,{timeout:90000});
        await game.locator(".try-reset").click();
        assert.equal(await text(),original);
    }
    mark("narrow");
    await page.goto(url+"?stale");
    await game.locator(".try-stage").scrollIntoViewIfNeeded();
    await game.evaluate(el=>{if (el.dataset.state==="idle") el.querySelector(".try-start").click();});
    await game.locator(".try-status.error").waitFor();
    assert.match(await game.locator(".try-status").innerText(),lang==="en"?/Reload this page/:/Перезагрузите страницу/);
    assert.equal(await game.locator("canvas").count(),0);
    assert.equal(stats.story,0);
    assert.deepEqual(errors,[]);
    mark("stale");
    await page.close();
}

await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
try {
    for (const {type,options,key,backend} of players()) {
        const browser = await type.launch(options);
        try {
            console.log(key,browser.version(),build);
            const ctx = await browser.newContext({viewport:{width:1480,height:940}});
            if (downloads) {
                for (const lang of ["en","ru"]) await check(ctx,key,lang,backend);
            } else {
                const origin = "http://127.0.0.1:"+server.address().port;
                for (const entry of entries) {
                    for (const lang of ["en","ru"]) {
                        const target = key+"/"+lang+"/"+entry.ID;
                        try {
                            await checkCatalog(ctx,key,lang,origin,build,entry,lang==="en"?320:390);
                            assert.equal(stats.story,0);
                            console.log("catalog",target,"checked");
                        } catch (error) {
                            console.error("FAIL",target,error.message.slice(0,1024));
                            process.exitCode=1;
                        }
                    }
                }
            }
            await ctx.close();
        } finally { await browser.close(); }
    }
} finally { server.close(); }
