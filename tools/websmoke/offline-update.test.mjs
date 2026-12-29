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
const originalKey = "aego-game:"+scope+"#"+original;
const installedKey = "aego-game:"+scope+"#"+revision;
const entry = (str, name) => ({url:"data/"+name+".aepak", size:str.length, sha256:digest(str),
    blocks:Array.from(str,(value,offset)=>({offset,bytes:1,sha256:digest(value)}))});

function fixture({badInventory=false,badSource=false,corrupt=false,full=false}={}) {
    const old = entry("abcde","old"), data = "abxyde", next = entry(data,"new");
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
            return {put:async (url,response)=>staged.set(String(url),await response.text())};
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
    const self = {
        registration:{scope,active:{scriptURL:scope+"offline.js?v="+original}},
        location:{href:scope+"offline.js?v="+revision},
        clients:{matchAll:async()=>[]},addEventListener(){}
    };
    const run = vm.runInNewContext(source+"\n() => stage(false)",{
        revision,files:[next],self,caches,fetch,crypto:webcrypto,URL,AbortController,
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
