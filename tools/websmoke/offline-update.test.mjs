import assert from "node:assert/strict";
import {createHash,webcrypto} from "node:crypto";
import {readFileSync} from "node:fs";
import test from "node:test";
import vm from "node:vm";

const source = ["delivery","patch","offline"].map(file =>
    readFileSync(new URL("../../app/export/web/"+file+".js",import.meta.url),"utf8")).join("\n");
const digest = bytes => createHash("sha256").update(bytes).digest("hex");
const scope = "https://game.test/example/offline/";
const original = "a".repeat(64);
const revision = "b".repeat(64);
const gameIdentity = {project:"c".repeat(64),code:"d".repeat(64)};
const identity = "&"+new URLSearchParams(gameIdentity);
const originalKey = "aego-game:"+scope+"#"+original;
const installedKey = "aego-game:"+scope+"#"+revision;
const entry = (str, name) => ({url:"data/"+digest(name)+".aepak", size:str.length, sha256:digest(str),
    blocks:Array.from(str,(value,offset)=>({offset,bytes:1,sha256:digest(value)}))});

function fixture({badInventory=false,badSource=false,corrupt=false,full=false,invalid}={}) {
    const old = entry("abcde","old"), data = "abxyde", next = entry(data,"new");
    if (invalid==="size") next.size = Number.MAX_SAFE_INTEGER;
    if (invalid==="path") next.url = "../bad";
    const previous = new Map([[scope+old.url,badSource?"abcfz":"abcde"],
        [scope+".inventory",badInventory?"invalid":JSON.stringify([old])]]);
    const staged = new Map();
    const requests = [];
    const caches = {
        match:async (url,{cacheName})=>{
            assert.equal(cacheName,originalKey);
            const raw = previous.get(String(url));
            return raw && new Response(raw);
        },
        open:async key=>{
            assert.equal(key,installedKey);
            return {put:async (url,response)=>staged.set(String(url),await response.text()),
                match:async url=>staged.has(String(url))?new Response(staged.get(String(url))):undefined};
        },
        delete:async key=>{
            assert.equal(key,installedKey);
            staged.clear();
        }
    };
    const fetch = async (path, options) => {
        assert.equal(new URL(path,scope).href,new URL("../"+next.url,scope).href);
        const range = options.headers?.Range;
        requests.push(range);
        if (!range || full) return new Response(corrupt?"abzzde":data);
        assert.equal(range,"bytes=2-3");
        return new Response(corrupt?"zz":"xy",{status:206,headers:{"Content-Range":"bytes 2-3/6"}});
    };
    const active = new URLSearchParams(gameIdentity);
    if (invalid==="project" || invalid==="code") active.set(invalid,"e".repeat(64));
    const self = {
        registration:{scope,active:{scriptURL:scope+"offline.js?v="+original+"&"+active}},
        location:{href:scope+"offline.js?v="+revision+identity+"&catalog="+(invalid==="catalog"?original:digest(JSON.stringify([next])))},
        clients:{matchAll:async()=>[]},addEventListener(){}
    };
    const run = vm.runInNewContext(source+"\n() => stage(false)",{
        revision,gameIdentity,files:[next],self,caches,fetch,crypto:webcrypto,URL,AbortController,
        Blob,Response,setTimeout,clearTimeout
    });
    return {run,requests,staged,previous,old:scope+old.url,next:scope+next.url,data};
}

for (const full of [true,false]) {
    test("offline update merges adjacent blocks and verifies the result, full response "+full,async()=>{
        const f = fixture({full});
        await f.run();
        assert.deepEqual(f.requests,["bytes=2-3"]);
        assert.equal(f.staged.get(f.next),f.data);
        assert.equal(f.previous.get(f.old),"abcde");
        assert.equal(f.staged.has(f.old),false);
    });
    test("bad update cannot publish or modify the active cache, full response "+full,async()=>{
        const f = fixture({full,corrupt:true});
        await assert.rejects(f.run);
        assert.equal(f.staged.size,0);
        assert.equal(f.previous.get(f.old),"abcde");
    });
}

for (const mode of ["badSource","badInventory"]) {
    test("recover "+mode+" with a verified full object",async()=>{
        const f = fixture({[mode]:true});
        await f.run();
        assert.equal(f.requests.at(-1),undefined);
        assert.equal(f.staged.get(f.next),f.data);
    });
}

for (const invalid of ["project","code","path","size","catalog"]) {
    test("reject "+invalid+" before staging",async()=>{
        const f = fixture({invalid});
        await assert.rejects(f.run,/Invalid offline|Incompatible game/);
        assert.deepEqual(f.requests,[]);
        assert.equal(f.previous.get(f.old),"abcde");
        assert.equal(f.staged.size,0);
    });
}

for (const valid of [true,false]) {
    test("only reuse verified staging bytes after a restart, valid "+valid,async()=>{
        const f = fixture();
        f.staged.set(f.next,valid?f.data:"broken");
        await f.run();
        assert.equal(f.staged.get(f.next),f.data);
        assert.deepEqual(f.requests,valid?[]:["bytes=2-3"]);
    });
}

const installerSource = readFileSync(new URL("../../app/export/web/offline.html",import.meta.url),"utf8")
    .split("<script>")[1].split("</script>")[0];

for (const language of ["ru","en"]) {
    test("late progress preserves the instruction to close the old game in "+language, async()=>{
        const origin = new URL(scope).origin;
        const fields = Object.fromEntries(["size","install","status","play","previous","online","progress"]
            .map(id=>[id,{hidden:id==="play" || id==="previous"}]));
        const active = {scriptURL:scope+"offline.js?v="+original+"&"+new URLSearchParams(gameIdentity)};
        let onMessage,change;
        const worker = {
            state:"installing",
            addEventListener(name,listener) {assert.equal(name,"statechange");change=listener;},
            removeEventListener(name,listener) {assert.equal(listener,change);}
        };
        const api = {
            addEventListener(name,listener) {assert.equal(name,"message");onMessage=listener;},
            getRegistration:async()=>({scope,active}),
            register:async url=>{
                worker.scriptURL=url.href;
                return {installing:worker,active};
            }
        };
        vm.runInNewContext(installerSource,{
            document:{
                documentElement:{dataset:{...gameIdentity,revision,bytes:"1024",catalog:"test"}},
                querySelector:id=>fields[id],getElementById:id=>fields[id]
            },
            location:{origin,href:new URL("../offline.html",scope).href},
            URL,window:{addEventListener(){}},navigator:{language,serviceWorker:api},
            caches:{keys:async()=>[]},isSecureContext:true
        });
        await fields.install.onclick();
        const progress = received=>onMessage({origin,source:worker,data:{revision,received}});
        progress(512);
        assert.equal(fields.progress.value,512);
        worker.state="installed";
        change();
        const hint = fields.status.textContent;
        assert.match(hint,language==="ru"?/Закройте вкладки/:/Close the previous/);
        progress(1024);
        assert.equal(fields.status.textContent,hint);
        worker.state="activated";
        change();
        assert.equal(fields.play.hidden,false);
    });
}
