import assert from "node:assert/strict";
import fs from "node:fs";
import {createHash} from "node:crypto";
import http from "node:http";
import path from "node:path";
import {fileURLToPath} from "node:url";
import { chromium, firefox } from "playwright-core";
import { verifyEditedArchive } from "./try-archive.mjs";

const root=path.resolve(process.argv[2]||"../../site");
const output=path.resolve(process.argv[3]||"../../.cache/story-try");
fs.mkdirSync(output,{recursive:true});
const mime={".js":"text/javascript",".wasm":"application/wasm",".html":"text/html",".css":"text/css",".svg":"image/svg+xml"};
const server=http.createServer((req,res)=>{
    const name=path.join(root,new URL(req.url,"http://local").pathname);
    if(!name.startsWith(root+path.sep)||!fs.statSync(name,{throwIfNoEntry:false})?.isFile()){
        res.writeHead(404);res.end();return;
    }
    res.writeHead(200,{"Content-Type":mime[path.extname(name)]||"application/octet-stream"});
    fs.createReadStream(name).pipe(res);
});
await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
const origin="http://127.0.0.1:"+server.address().port;
const digest=bytes=>createHash("sha256").update(bytes).digest("hex");
const runner=digest(fs.readFileSync(fileURLToPath(import.meta.url)));
const build=JSON.parse(fs.readFileSync(path.join(root,"docs-build.json"),"utf8"));
const wasm=digest(fs.readFileSync(path.join(root,"try/story.wasm")));
fs.copyFileSync(path.join(root,"docs-build.json"),path.join(output,"docs-build.json"));
fs.copyFileSync(path.join(root,"try/story.wasm"),path.join(output,"story.wasm"));
const pages={dialogue:["dialogue","line"],sequence:["sequence"],audio:["mix","music"],video:["video","record"]};

async function check(browser,tag,lang) {
    const narrow=Boolean(lang);
    const locale=narrow?"ru":"en";
    const dir=path.join(output,tag,locale);
    fs.mkdirSync(dir,{recursive:true});
    const reports=[];
    const page=await browser.newPage({viewport:{width:narrow?390:1440,height:narrow?844:1000},acceptDownloads:true});
    const errors=[];
    page.on("pageerror",err=>{console.error(err.message);errors.push(err.message)});
    page.setDefaultTimeout(15000);
    const action=(id,op)=>page.locator("#try-"+id+" [data-op="+op+"]");
    const control=(id,key)=>page.locator("#try-"+id+" [data-control="+key+"]");
    const card=id=>page.locator("#try-"+id);
    const status=id=>card(id).locator(".story-status").textContent();
    const value=id=>card(id).locator(".story-values").textContent();
    const pixels=id=>card(id).locator("canvas").evaluate(c=>c.toDataURL());
    const fetchFile=async(id,selector,name)=>{
        const target=path.join(dir,name);
        const [dl]=await Promise.all([page.waitForEvent("download"),card(id).locator(selector).click()]);
        await dl.saveAs(target);
        return target;
    };
    async function wait(id,re){
        await page.waitForFunction(([id,s])=>{
            const block=document.getElementById("try-"+id);
            if(block.dataset.phase==="failed")throw Error(block.querySelector(".story-status").textContent);
            return new RegExp(s).test(block.querySelector(".story-values").textContent);
        },[id,re.source]).catch(async err=>{console.error(id,await value(id),await status(id));throw err});
    }
    for(const [name,list] of Object.entries(pages)){
        const url=origin+lang+(name==="audio"?"/audio":"/ref/aego/"+name)+".html";
        if(name==="dialogue")await page.route("**/try/story.wasm*",r=>r.fulfill({status:503,body:"unavailable"}),{times:1});
        await page.goto(url);
        for(const id of list){
            await action(id,"start").click();
            if(id==="dialogue"){
                await page.waitForSelector("#try-dialogue[data-phase=failed]");
                await action(id,"start").click();
            }
            await page.waitForSelector("#try-"+id+":is([data-phase=ready],[data-phase=failed])");
            assert.equal(await card(id).getAttribute("data-phase"),"ready",await status(id));
            const baseline=await value(id);
            const original=await pixels(id);
            assert.ok(original.length>1000);
            assert.ok(await card(id).evaluate(el=>el.scrollWidth<=el.clientWidth+1),"overflow "+id);
            assert.ok(await card(id).locator("h3 .ic").count());
            if(id==="dialogue"){
                const release=card(id).locator('[data-answer="release"]');
                assert.ok(await release.isDisabled());
                await control(id,"Powered").check();
                await release.click();
                await wait(id,/opening/);
                await control(id,"Language").selectOption(narrow?"en":"ru");
            }else if(id==="line"){
                await wait("dialogue",/opening/);
                await control(id,"Speed").fill("12");
                await control(id,"Emotion").selectOption("relief");
                await control(id,"Take").selectOption("studio");
                await wait(id,/studio.*relief/);
                assert.notEqual(await pixels(id),original);
                assert.ok(await card(id).locator("mark").textContent());
                await action(id,"sound").click();
                await wait(id,/studio.*neutral/);
                await control(id,"Mute").check();
            }else if(id==="sequence"){
                await control(id,"End").fill("1500");
                assert.notEqual(await pixels(id),original);
                await control(id,"Marker").fill("4800");
                await card(id).locator('[data-skip="-1"]').click();
                await wait(id,/0 → 1/);
                await card(id).locator('[data-skip="1"]').click();
                await wait(id,/1 → 1/);
            }else if(id==="mix"){
                if(!narrow){
                    await page.evaluate(()=>{
                        const original=AudioContext.prototype.resume;
                        AudioContext.prototype.resume=function(){
                            AudioContext.prototype.resume=original;
                            return new Promise(()=>{});
                        };
                    });
                    await action(id,"sound").click();
                    await card(id).locator(".story-status").filter({hasText:"Audio blocked"}).waitFor();
                }
                await action(id,"sound").click();
                await wait(id,/FX -[0-9]/);
                await control(id,"Send").fill("85");
                await control(id,"Listener").fill("-3");
                await wait(id,/Outside|Снаружи/);
                await control(id,"Snapshot").check();
            }else if(id==="music"){
                await action("mix","sound").click();
                await action(id,"sound").click();
                await control(id,"Stem").check();
                const other=await value("mix");
                await control(id,"Section").selectOption("alarm");
                await wait(id,/96000|192000/);
                await wait(id,/^alarm/);
                assert.notEqual(other,await value("mix"));
                await action("mix","reset").click();
                await wait(id,/^alarm/);
            }else if(id==="video"){
                await control(id,"MS").fill("1550");
                await wait(id,/PTS 1\.54/);
                assert.notEqual(await pixels(id),original);
                await control(id,"Language").selectOption(narrow?"en":"ru");
                assert.ok(await card(id).locator(".story-line").textContent());
                await control(id,"Subtitles").uncheck();
                assert.equal(await card(id).locator(".story-line").textContent(),"");
                await control(id,"Mute").check();
            }else if(id==="record"){
                await action(id,"capture").click();
                await action(id,"reset").click();
                await control(id,"MS").fill("1280");
                await fetchFile(id,"[data-op=png]","still.png");
                await fetchFile(id,"[data-op=capture]","hud.mkv");
                await control(id,"HUD").uncheck();
                await fetchFile(id,"[data-op=capture]","clean.mkv");
            }
            const edited=await value(id);
            const picture=await pixels(id);
            if(id!=="record")assert.notEqual(baseline,edited);
            else assert.notEqual(picture,original);
            {
                await card(id).locator("summary").click();
                if(id==="dialogue")await fetchFile(id,"[data-original]","original.zip");
                const file=await fetchFile(id,"[data-op=archive]",id+".zip");
                const scene=await fetchFile(id,"[data-op=scene]",id+".aescene");
                verifyEditedArchive(file,"scenes/main.aescene",fs.readFileSync(scene));
                await card(id).locator("summary").click();
            }
            await card(id).evaluate(el=>el.scrollIntoView({block:"center"}));
            await card(id).screenshot({style:"header { visibility:hidden }",path:path.join(dir,id+".png")});
            await action(id,"reset").click();
            const reset=await value(id);
            assert.equal(reset,baseline,"reset "+id);
            const files=["original.zip",id+".zip",id+".aescene",id+".png"];
            if(id==="record")files.push("hud.mkv","clean.mkv","still.png");
            const hashes=Object.fromEntries(files.map(file=>[file,digest(fs.readFileSync(path.join(dir,file)))]));
            reports.push({id, locale, browser:tag, version:browser.version(), viewport:page.viewportSize(),
                build:build.buildID, commit:build.commit, wasm, runner, baseline, edited, reset, hashes,
                initialCanvas:digest(original), editedCanvas:digest(picture)});
            if(id==="dialogue"){
                await control(id,"Powered").check();
                await card(id).locator('[data-answer="release"]').click();
            }
            console.log(tag,lang||"/en",id,"OK");
        }
    }
    assert.deepEqual(errors,[]);
    await page.close();
    for(const report of reports)fs.writeFileSync(path.join(dir,report.id+".json"),JSON.stringify(report));
}
try{
    for(const name of ["chromium","firefox"]){
        const browser=await (name==="chromium"?chromium.launch({executablePath:process.env.CHROMIUM||"/usr/bin/chromium",args:["--no-sandbox","--disable-dev-shm-usage"]}):firefox.launch({executablePath:process.env.FIREFOX||undefined,firefoxUserPrefs:{"media.volume_scale":"0.0"}}));
        try{
            console.log(name,browser.version());
            for(const lang of ["","/ru"])await check(browser,name,lang);
        }finally{await browser.close()}
    }
}finally{server.close()}
