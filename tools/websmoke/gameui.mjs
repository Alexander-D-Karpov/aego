// Exercise exported games exclusively through the canvas and runtime counters.
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { PNG } from "pngjs";

const { chromium, firefox } = await import(process.env.PLAYWRIGHT_MODULE ?? "playwright-core");
const root = fs.realpathSync(process.argv[2]);
const results = path.resolve(process.argv[3]);
const scenario = process.argv[4] || "station";
const release = fs.readFileSync(path.join(root,"export.aetext"),"utf8").includes('profile="release"');
assert.ok(["classic","radio","platformer","topdown","station","last-signal"].includes(scenario));
const multi = ["platformer", "topdown", "last-signal"].includes(scenario);
const recovery = scenario === "last-signal" && process.env.AEGO_STORY_RECOVERY === "1";
let partial = false;
let truncateFirstRange = false;
const archive = [];
let delivery = { bytes: 0 };
fs.mkdirSync(results, { recursive: true });
const mime = { ".html": "text/html", ".js": "text/javascript", ".wasm": "application/wasm", ".json": "application/json" };
const server = http.createServer((req, res) => {
    const url = new URL(req.url, "http://localhost");
    const name = url.pathname === "/" ? "/index.html" : url.pathname;
    const file = path.resolve(root, "." + name);
    if (!file.startsWith(root + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile() ||
        !fs.realpathSync(file).startsWith(root + path.sep)) {
        res.writeHead(404).end();
        return;
    }
    const current = delivery;
    const send = (status, headers) => {
        res.once("finish", () => { current.bytes += headers["Content-Length"]; });
        res.writeHead(status, headers);
    };
    if (file.endsWith(".aepak")) {
        const size = fs.statSync(file).size;
        const range = /^bytes=(\d+)-(\d+)$/.exec(req.headers.range ?? "");
        if (partial && range) {
            const start = Number(range[1]), end = Number(range[2]);
            if (start > end || end >= size) { res.writeHead(416).end(); return; }
            // Reproduce a cached fragment with a correct Content-Range and a short body.
            const last = truncateFirstRange && start < end ? Math.min(start + 1018, end - 1) : end;
            truncateFirstRange = false;
            const bytes = last - start + 1;
            archive.push({status:206, start, end, size, bytes});
            send(206, { "Content-Type": "application/octet-stream", "Content-Length": bytes,
                "Content-Range": `bytes ${start}-${end}/${size}`, "Accept-Ranges": "bytes" });
            fs.createReadStream(file, {start,end:last}).pipe(res);
            return;
        }
        archive.push({status:200, size, requestedRange:!!range});
    }
    send(200, { "Content-Type": mime[path.extname(file)] ?? "application/octet-stream", "Content-Length": fs.statSync(file).size });
    fs.createReadStream(file).pipe(res);
});

async function advance(page, frames = 4) {
    const before = await page.evaluate(() => aegoGame.frames());
    await page.waitForFunction(n => aegoGame.frames() >= n, before + frames, { timeout: 20000 });
}

function count(image, x, y, w, h, test) {
    let n = 0;
    for (let j = y; j < y + h; j++) {
        for (let i = x; i < x + w; i++) {
            const k = 4 * (j * image.width + i);
            if (test(image.data[k], image.data[k+1], image.data[k+2])) n++;
        }
    }
    return n;
}
// The export toolbar reserves the first 48 CSS pixels. World coordinates remain unchanged.
const toolbar = 48;
const centerY = y => y + toolbar / 2;
const teal = (r,g,b) => g > 145 && g-r > 50 && b > 110;
const gold = (r,g,b) => r > 160 && r-b > 70;
const white = (r,g,b) => Math.min(r,g,b) > 170;

async function captureLoss(page, capture) {
    for (const reason of ["outside", "blur", "visibility"]) {
        await page.mouse.move(582, centerY(355));
        await page.mouse.down();
        await advance(page, 2);
        if (reason === "outside") {
            await page.mouse.move(772, 260);
        } else if (reason === "blur") {
            await page.evaluate(() => window.dispatchEvent(new Event("blur")));
        } else {
            await page.evaluate(() => {
                Object.defineProperty(document, "hidden", {configurable:true, value:true});
                document.dispatchEvent(new Event("visibilitychange"));
            });
            await page.waitForTimeout(150);
            await page.evaluate(() => {
                delete document.hidden;
                document.dispatchEvent(new Event("visibilitychange"));
            });
        }
        await page.mouse.up();
        const after = await capture("cancel-" + reason);
        assert.ok(count(after, 375,236,40,68,teal)>200, reason + " activated cancelled press");
    }
}

async function languages(page, capture) {
    const button = page.locator("#mute");
    if (await button.getAttribute("aria-label") === "Unmute") await button.click();
    const change = async label => {
        const start = Date.now();
        await page.mouse.click(880, 94);
        await page.mouse.move(740, 232);
        const sample = await capture(label);
        return { ms: Date.now()-start, ink: count(sample,345,112,270,42,white) };
    };
    const before = await page.evaluate(() => performance.getEntriesByType("resource").length);
    const ru = await change("language-ru");
    const ar = await change("language-ar");
    const en = await change("language-en");
    assert.ok(Math.min(ru.ink, ar.ink, en.ink)>40 && new Set([ru.ink,ar.ink,en.ink]).size===3,
        "language changes did not reach title " + JSON.stringify({ru,ar,en}));
    const bytes = await page.evaluate(n => performance.getEntriesByType("resource").slice(n)
        .reduce((s, e) => s + e.transferSize, 0), before);
    assert.equal(bytes, 0, "language switch fetched data while offline");
    return {ru,ar,en,bytes};
}

async function editName(page) {
    await page.mouse.click(380,centerY(272));
    const el = page.locator("textarea[data-aego-input]");
    await el.waitFor({state:"attached"});
    const x = async () => {
        await advance(page,2);
        return el.evaluate(t => {
            if (document.activeElement !== t) throw new Error("lost IME focus");
            return t.getBoundingClientRect().left;
        });
    };
    const compose = async (str,submit) => {
        await el.evaluate((t,[data,ok]) => {
            const send = (type,data) => t.dispatchEvent(new CompositionEvent(type,{data,bubbles:true}));
            send("compositionstart","");
            send("compositionupdate",data);
            t.dispatchEvent(new KeyboardEvent("keydown",{code:"Enter",key:"Enter",isComposing:true,bubbles:true}));
            send("compositionend",ok?data:"");
            if (ok) t.dispatchEvent(new InputEvent("input",{inputType:"insertFromComposition",data,bubbles:true}));
        },[str,submit]);
    };
    const a = await x();
    assert.ok(a>240 && a<360, "candidate outside input "+a);
    await compose("文",false);
    assert.equal(await x(),a,"cancelled composition");
    await compose("X",true);
    const b = await x();
    assert.ok(b>a,"commit did not move caret");
    await compose("X",true);
    const c = await x();
    assert.ok(Math.abs((c-b)-(b-a))<2,"repeated composition");
    await page.keyboard.press("Control+z");
    assert.equal(await x(),b,"composition committed twice");
    await page.keyboard.press("x");
    const before = await x();
    assert.ok(before>b,"beforeinput");
    await el.evaluate(t => {
        const d = new DataTransfer();
        d.setData("text/plain","И".repeat(15)+"A駅"+"語".repeat(5000));
        const paste = new ClipboardEvent("paste",{clipboardData:d,bubbles:true,cancelable:true});
        // Firefox constructs an empty clipboard for synthetic paste events.
        if (paste.clipboardData !== d) Object.defineProperty(paste,"clipboardData",{value:d});
        t.dispatchEvent(paste);
    });
    assert.ok(await x()>before+50,"paste");
    await page.keyboard.press("Control+z");
    assert.equal(await x(),before,"paste split across history");
    await page.keyboard.insertText("e\u0301");
    await advance(page,2);
    await page.keyboard.press("Backspace");
    assert.equal(await x(),before,"grapheme split");
    await page.keyboard.press("Enter");
    await el.waitFor({state:"detached"});
    await advance(page,2);
}

async function relay(page, capture, fallback) {
    await page.setViewportSize({width:960,height:540});
    await advance(page);
    await page.touchscreen.tap(120,94+toolbar);
    await advance(page);
    const key = async k => { await page.keyboard.press(k); await advance(page,3); };
    const button = async index => {
        for (const pressed of [true,false]) {
            await page.evaluate(([i,p])=>{
                const pad = globalThis.aegoVirtualPad;
                pad.connected=true;
                pad.buttons[i].pressed=p;
                pad.buttons[i].value=Number(p);
            },[index,pressed]);
            await advance(page,3);
        }
    };
    await key("Enter");
    await key("Space");
    await button(9);
    await button(0);
    const shared=await capture("shared");
    assert.ok(count(shared,365,230,64,80,teal)>320,"missing pilot one");
    assert.ok(count(shared,533,230,64,80,gold)>320,"missing pilot two");
    await key("v");
    const split=await capture("vertical");
    assert.ok(count(split,208,228,64,68,teal)>290,"left camera");
    assert.ok(count(split,688,228,64,68,gold)>290,"right camera");
    await key("l");
    await advance(page,25);
    const lit=await capture("beacon");
    const cyan=(r,g,b)=>g>120 && b>100 && g>r+40;
    assert.ok(count(lit,190,193,100,35,cyan)>160,"beacon did not reach first view");
    const unchanged=(x,y,w,h)=>{
        for(let row=y;row<y+h;row++) {
            const start=(row*960+x)*4, end=start+w*4;
            assert.ok(split.data.subarray(start,end).equals(lit.data.subarray(start,end)), "unexpected light or shake at row "+row);
        }
    };
    unchanged(480,90,480,256);
    unchanged(84,6,255,55);
    if (!fallback) assert.ok(count(lit,200,204,80,16,cyan)>count(lit,200,208,80,7,cyan),"bloom halo missing");
    await button(9);
    const pack=await capture("personal");
    assert.ok(count(pack,580,122,275,58,white)>75,"missing personal menu");
    assert.ok(count(pack,208,228,64,68,teal)>290,"second menu covered first pilot");
    await button(1);
    await key("v");
    const rows=await capture("horizontal");
    assert.ok(count(rows,446,99,68,82,teal)>320 && count(rows,446,369,68,82,gold)>320,"top and bottom cameras");
    await page.evaluate(()=>{globalThis.aegoVirtualPad.connected=false});
    await advance(page);
    await button(9);
    await capture("confirm");
    await button(9);
    await button(0);
    await button(9);
    assert.ok(count(await capture("rejoin"),400,322,160,60,white)>35,"personal menu unavailable after rejoin");
}

async function checkAudio(page, silent, keyboard) {
    const button = page.locator("#mute");
    if (silent) {
        assert.ok(await button.isHidden());
        assert.ok(await page.evaluate(()=>!globalThis.AudioContext && !globalThis.aegoAudioStats));
        return;
    }
    const label = await button.getAttribute("aria-label");
    if (label === "Enable sound") {
        if (keyboard) await button.press("Enter");
        else await button.click();
        await page.waitForFunction(()=>JSON.parse(aegoAudioStats()).running);
        assert.equal(await button.getAttribute("aria-label"),"Mute");
        assert.ok(await page.evaluate(()=>document.activeElement.id==="game"));
    }
    if (await button.getAttribute("aria-label") === "Mute") await button.click();
    assert.equal(await button.getAttribute("aria-label"), "Unmute");
    assert.equal(await page.evaluate(() => aegoAudioMute()), true);
}

async function restoreGraphics(canvas) {
    const restored = await canvas.evaluate(c => {
        const extension = c.getContext("webgl2").getExtension("WEBGL_lose_context");
        if (!extension) return false;
        return new Promise(resolve => {
            c.addEventListener("webglcontextlost", event => {
                event.preventDefault();
                requestAnimationFrame(() => extension.restoreContext());
            }, { once: true });
            c.addEventListener("webglcontextrestored", event => resolve(event.isTrusted), { once: true });
            setTimeout(() => resolve(false), 8000);
            extension.loseContext();
        });
    });
    assert.ok(restored, "context restoration");
}

async function lastSignal(page, canvas, capture, id, info) {
    const film = process.env.AEGO_RECORD_STORY === "1";
    const bounds = await canvas.boundingBox();
    const scale = Math.min(bounds.width/704, bounds.height/396);
    const x = u => Math.round(bounds.x+bounds.width/2+(u-352)*scale);
    const y = v => Math.round(bounds.y+toolbar+bounds.height/2+(v-198)*scale);
    const click = async (u,v) => {
        await page.mouse.click(x(u),y(v));
        await page.mouse.move(x(300),y(90));
        await advance(page,6);
    };
    const ink = (image,u,v,w,h) => count(image,x(u),y(v),Math.round(w*scale),Math.round(h*scale),white);
    const portrait = image => count(image,x(101),y(101),Math.round(72*scale),Math.round(72*scale),
        (r,g,b) => r > 130 && r-b > 70);
    const mute = page.locator("#mute");
    await checkAudio(page, info.silent, info.renderer==="canvas");
    await canvas.focus();
    await advance(page, 3);
    const answer = image => ink(image,406,268,126,25);
    const first = image => ink(image,165,268,126,25);
    const message = image => {
        const data = [];
        for (let j=y(182);j<y(226);j++) {
            data.push(image.data.subarray(4*(j*image.width+x(108)),4*(j*image.width+x(596))));
        }
        return Buffer.concat(data);
    };
    await page.context().setOffline(true);
    await canvas.focus();
    // One tick per frame keeps the first line in progress during screenshot capture on software renderers.
    await page.evaluate(() => aegoGame.lockstep(true));
    await click(352,280);
    assert.equal(await page.locator("#vpad").count(),0,"virtual controls obscure direct touch targets");
    const typing = await capture("typing");
    assert.ok(portrait(typing)>400,"missing operator portrait during muted playback");
    await click(352,280);
    const request = await capture("request");
    assert.ok(!message(request).equals(message(typing)) && ink(request,300,268,104,25)>45,"first advance must reveal the current line with Continue");
    assert.ok(ink(request,472,268,115,25)>20 && ink(request,118,268,113,25)>20,"reading controls are missing from the line");
    assert.ok(ink(request,120,181,464,46)>200,"missing operator line");
    await click(352,280);
    const prompt = await capture("answers");
    await page.evaluate(() => aegoGame.lockstep(false));
    assert.ok(answer(prompt)>45 && first(prompt)>45 && ink(prompt,302,268,101,25)===0,"answer pair did not replace Continue");
    assert.ok(portrait(prompt)>400, "missing portrait on choice");
    await click(396,124);
    const transcript = await capture("transcript");
    assert.ok(ink(transcript,82,96,536,59)>100,"no operator line in transcript");
    await click(235,280);
    await page.keyboard.press("Escape");
    const back = await capture("back");
    assert.ok(answer(back)>45 && first(back)>45 && message(back).equals(message(prompt)),
        "a click through the transcript consumed the pending choice");
    if (!info.silent) {
        await mute.click();
        assert.equal(await page.evaluate(() => aegoAudioMute()), false);
        assert.equal(await mute.getAttribute("aria-label"), "Mute");
        if (recovery) {
            await page.waitForFunction(()=>JSON.parse(aegoAudioStats()).out>0);
            info.unlocked=await page.evaluate(()=>JSON.parse(aegoAudioStats()));
        }
    }
    await canvas.focus();
    await advance(page, 3);
    await click(639,40);
    const translated = await capture("translated");
    assert.ok(!message(translated).equals(message(prompt)) && answer(translated)>45,"language change dismissed the question or left its text unchanged");
    await click(639,40);
    await click(370,40);
    await page.waitForFunction(()=>Object.keys(localStorage).some(k=>k.endsWith("/receiver.aesave") && localStorage.getItem(k).length>256));
    await page.touchscreen.tap(x(470),y(280));
    await advance(page,6);
    const refused = await capture("later");
    assert.equal(portrait(refused),0,"operator remained after hanging up");
    assert.equal(answer(refused)+first(refused),0,"decline did not dismiss both replies");
    assert.ok(ink(refused,300,268,104,25)>45,"missing call back action");
    await click(506,40);
    const loaded = await capture("loaded");
    assert.ok(answer(loaded)>45 && first(loaded)>45,"load did not restore the question");
    assert.ok(message(loaded).equals(message(prompt)),"load changed the operator line");
    await click(235,280);
    const accepted = await capture("accepted");
    assert.ok(!message(accepted).equals(message(refused)) && ink(accepted,120,181,464,46)>200,"operator failed to confirm the task");
    assert.equal(ink(accepted,132,282,435,16),0,"consumed answer is still available");
    const relay = (image,u) => ink(image,u,310,137,21);
    assert.ok(relay(accepted,124)>20 && relay(accepted,283)>20,"relay switches are missing");
    await click(189,319);
    const half = await capture("one");
    assert.ok(relay(half,124)>relay(accepted,124),"relay A did not light up");
    await click(189,319);
    assert.ok(message(half).equals(message(await capture("repeated"))),"same relay counted twice");
    await click(506,319);
    const locked = await capture("locked");
    assert.ok(!message(locked).equals(message(half)),"missing reason for the disabled answer");
    await click(222,258);
    assert.ok(message(locked).equals(message(await capture("denied"))),"opened without relay B");
    await click(352,307);
    const resumed = await capture("resumed");
    assert.ok(message(half).equals(message(resumed)) && relay(resumed,283)>20,"return did not restore the relay panel");
    await click(352,319);
    const power = await capture("both");
    assert.ok(!message(half).equals(message(power)) && relay(power,283)>relay(half,283),"relay B did not power the station");
    await page.evaluate(() => aegoGame.lockstep(true));
    await click(508,319);
    const intro = await capture("approach");
    const lower = v => v - toolbar / scale;
    const skipText = image => ink(image,475,lower(341),121,30);
    assert.ok(skipText(intro)>45,"missing intro skip action");
    await click(537,lower(357));
    const decision = await capture("decision");
    assert.ok(ink(decision,136,246,190,24)>50 && ink(decision,364,246,200,24)>50,"missing final decision after skipping intro");
    if (film) {
        await page.waitForFunction(() => {
            const audio = JSON.parse(aegoAudioStats());
            return audio.running && audio.consumed > 0;
        });
        await page.locator("#record-panel").click();
        await page.locator("#record-start").click();
        await page.locator("#record-panel").click();
        assert.ok(await page.evaluate(()=>aegoRecording.status().active && aegoRecording.status().audio));
        assert.ok(await canvas.evaluate(c=>c===document.activeElement), "closing the recorder should return focus to Game View");
        await advance(page,3);
    }
    await click(222,258);
    // Wait against a single lockstep clock. Screenshots and network fetches also consume frames.
    const origin = await page.evaluate(() => aegoGame.frames());
    const at = async (ticks, label) => {
        await page.waitForFunction(f => aegoGame.frames() >= f, origin + ticks - 10, { timeout: film ? 90000 : 30000 });
        return capture(label);
    };
    const releasing = await capture("opening");
    const gate = image => count(image,x(426),y(144),Math.round(64*scale),Math.round(108*scale),
        (r,g,b)=>r<115 && g>174 && b>140);
    assert.ok(skipText(releasing)>45 && gate(releasing)<20,"missing Skip or premature gate");
    const beforeMovie = archive.length;
    if (partial) await page.context().setOffline(false);
    const unlocked = await at(132,"unlocked");
    assert.ok(gate(unlocked)>1400,"open gate missing from the airlock camera");
    // The controls sit on the safe bottom edge. The rail uses the camera's full viewport.
    const sun = image => count(image,x(390),y(lower(123)),Math.round(66*scale),Math.round(65*scale),
        (r,g,b)=>r>200 && g>119 && r-b>48);
    // Sample only station windows between the header and caption.
    const lamps = image => count(image,x(175),y(lower(211)),Math.round(354*scale),Math.round(42*scale),
        (r,g,b)=>r>176 && g>112 && r-b>68);
    const archiveOn = await at(178,"archive-on");
    const menu = image => ink(image,310,25,125,30)>40 && ink(image,445,25,125,30)>40;
    assert.ok(menu(archiveOn),"station video obscures the save or load control");
    assert.ok(sun(archiveOn)>80 && lamps(archiveOn)>110, "missing station recording or powered relays");
    if (partial) assert.ok(archive.slice(beforeMovie).some(r=>r.status===206),"no movie pages fetched on demand");
    else assert.equal(archive.length,beforeMovie,"full archive downloaded again during playback");
    const readSlot = () => page.evaluate(()=>Object.entries(localStorage).find(([k])=>k.endsWith("/receiver.aesave"))?.[1]);
    if (!film) {
        const prior = await readSlot();
        if (recovery) {
            info.voice = await page.evaluate(()=>globalThis.aegoAudioStats ? JSON.parse(aegoAudioStats()) : null);
        }
        await click(370,40);
        await page.waitForFunction(old=>Object.entries(localStorage).some(([k,v])=>k.endsWith("/receiver.aesave") && v!==old),prior);
    }
    if (recovery && !info.silent) {
        info.paused = await page.evaluate(async()=>{
            const state = () => JSON.parse(aegoGame.stats());
            Object.defineProperty(document,"hidden",{value:true,configurable:true});
            document.dispatchEvent(new Event("visibilitychange"));
            const before = state();
            await new Promise(r=>setTimeout(r,350));
            const after = state(), audio=JSON.parse(aegoAudioStats());
            delete document.hidden;
            document.dispatchEvent(new Event("visibilitychange"));
            return {before:before.ticks,after:after.ticks,audio:audio.running,simulated:true};
        });
        assert.equal(info.paused.before,info.paused.after);
        assert.equal(info.paused.audio,false);
        await page.waitForFunction(()=>JSON.parse(aegoAudioStats()).running);
        info.resumed=await page.evaluate(()=>JSON.parse(aegoAudioStats()).running);
        if (info.renderer === "webgl2") {
            await restoreGraphics(canvas);
            info.contextRestored=true;
        }
        const fresh = await capture("recover");
        info.afterResume = {sun:sun(fresh),title:ink(fresh,115,lower(295),470,29)};
        assert.ok(info.afterResume.sun>80 && info.afterResume.title>50,"video or caption missing after resume");
    }
    const archiveOff = await at(292,"archive-off");
    assert.ok(sun(archiveOff)>80 && lamps(archiveOff)<lamps(archiveOn)*0.5,"recording did not show the blackout");
    assert.ok(ink(archiveOff,115,lower(295),470,29)>50,"missing station report");
    if (film) {
        const {recordedArchive}=await import("./recording.mjs");
        return recordedArchive(page,id,results);
    }
    await click(506,40);
    const rewind = await capture("rewound");
    info.station = {on:lamps(archiveOn),off:lamps(archiveOff),seek:lamps(rewind),
        caption:ink(rewind,115,lower(295),470,29),header:menu(rewind),recovered:sun(rewind)};
    assert.ok(sun(rewind)>80 && lamps(rewind)>110 && ink(rewind,115,lower(295),470,29)>50,
        "loading an in-film save did not restore the powered station and caption");
    if (partial) await page.context().setOffline(true);
    const room = image => count(image,x(480),y(lower(226)),Math.round(164*scale),Math.round(14*scale),
        (r,g,b)=>r<50 && g>66 && g<105 && b>86 && b<123);
    const board = image => {
        const data = [];
        // Compare the teal glyph mask. The two cameras clear to different colors.
        for (let j=y(63);j<y(87);j++) for (let i=x(307);i<x(400);i++) {
            const k = 4*(j*image.width+i);
            data.push(Number(image.data[k+1]>165 && image.data[k+2]>150 && image.data[k]<140));
        }
        assert.ok(data.includes(1), "coin text missing");
        return Buffer.from(data);
    };
    const radio = image => ink(image,250,lower(341),205,30);
    await click(530,lower(355));
    await page.evaluate(() => aegoGame.lockstep(false));
    await advance(page,15);
    let paid = await capture(partial ? "offline" : "paid");
    if (partial) {
        assert.equal(room(paid),0,"entered the unloaded platform while offline");
        assert.ok(ink(paid,475,lower(341),121,30)>45 && radio(paid)===0,"missing Retry after failed range request");
        const credited = board(paid);
        const requests = archive.length;
        await page.context().setOffline(false);
        await click(530,lower(355));
        await advance(page,25);
        paid = await capture("paid");
        assert.ok(archive.slice(requests).some(r=>r.status===206),"Retry did not fetch missing platform data");
        assert.ok(credited.equals(board(paid)),"retry changed the reward");
    }
    assert.ok(room(paid)>300 && radio(paid)>50,"missing track or radio after the scene transition");
    assert.ok(!board(unlocked).equals(board(paid)),"missing reward");
    const previous = await readSlot();
    await click(370,40);
    await page.waitForFunction(old=>Object.entries(localStorage).some(([k,v])=>k.endsWith("/receiver.aesave") && v!==old),previous);
    await click(506,40);
    await advance(page,15);
    const restored = await capture("restored");
    assert.ok(board(paid).equals(board(restored)) && room(restored)>300,"reward or platform lost after load");
    await click(352,lower(355));
    const final = await capture("return-call");
    info.lastLine=ink(final,110,181,470,46);
    assert.ok(board(paid).equals(board(final)) && info.lastLine>150,"call back changed the reward or lost the final line");
}

async function checkExport(page, canvas, capture, before, id, info) {
    const stats = () => page.evaluate(() => JSON.parse(aegoGame.stats()));
    const start = await stats();
    assert.ok(start.ticks > 0, "no simulation ticks");
    if (release) assert.ok(archive.length, "no prepared archive");
    if (scenario === "last-signal") return lastSignal(page, canvas, capture, id, info);
    if (multi) {
        if (release) assert.ok(archive.some(r => partial ? r.status === 206 : r.requestedRange), "no archive range request");
        await canvas.focus();
        await page.keyboard.down("d");
        await advance(page, 15);
        await page.keyboard.up("d");
        const moved = await capture("walk");
        assert.ok(!moved.data.equals(before.data), "game view unchanged");
        assert.ok((await stats()).ticks > start.ticks, "input stopped time");
        if (scenario === "topdown") return;
        // Foundry's Vitals panel is 188 px wide here, with 8 px padding on both sides.
        const health = (r,g,b) => r === 245 && g === 121 && b === 71;
        assert.equal(count(before,16,toolbar+11,172,5,health),172*5,
            "missing or tinted platformer health bar above the post-processed world");
    } else {
        await page.context().setOffline(true);
        assert.ok(count(before,405,205,150,130,(r,g,b)=>r>180&&r-g>55&&b<90)>5000,"missing 2D starter sprite");
        if (scenario === "classic") {
            await advance(page);
            assert.ok((await stats()).ticks > start.ticks, "legacy project stopped offline");
            return;
        }
        assert.ok(count(before,24,51+toolbar,180,11,(r,g,b)=>g-r>80 && g>115 && b>95)>1000, "missing Health HUD");
    }
    if (scenario === "radio") await page.mouse.click(876,42+toolbar);
    else await page.keyboard.press("Escape");
    await advance(page,15);
    const paused = await stats();
    const dialog = await capture("pause");
    assert.ok((await stats()).ticks === paused.ticks, "pause did not freeze simulation");
    assert.ok(!dialog.data.equals(before.data), "menu was invisible");
    await page.keyboard.press("Enter");
    await advance(page,15);
    assert.ok((await stats()).ticks > paused.ticks, "resume did not restart simulation");
    if (scenario === "radio") {
        await page.mouse.move(10,10);
        const resumed = await capture("resume");
        assert.ok(resumed.data.equals(before.data),"resume changed the starter screen");
    }
}

async function run(browser, name, fallback, controls = false, silent = false) {
    const id = name + (fallback ? "-canvas" : "-webgl") + (silent ? "-noaudio" : "");
    archive.length = 0;
    delivery = { bytes: 0 };
    partial = release && !fallback;
    truncateFirstRange = partial && recovery && silent;
    const errors = [];
    const page = await browser.newPage({ viewport: { width: 960, height: 540 }, hasTouch: true,
        deviceScaleFactor: fallback && scenario === "station" ? 1.25 : 1 });
    page.on("pageerror", e => errors.push(e.message));
    const external = [];
    if (recovery) {
        page.on("request", request => {
            const url = new URL(request.url());
            if (url.protocol === "blob:" || url.protocol === "data:") return;
            if (url.origin !== "http://127.0.0.1:"+server.address().port) external.push(url.origin);
        });
    }
    if (controls || process.env.AEGO_RECORD_STORY === "1") {
        await page.addInitScript(() => {
            for (const operation of ["getUserMedia","getDisplayMedia"]) {
                if (!navigator.mediaDevices?.[operation]) continue;
                navigator.mediaDevices[operation] = () => {
                    globalThis.externalCapture = operation;
                    throw Error("Only game audio belongs in a recording");
                };
            }
        });
    }
    const capture = async label => {
        await advance(page);
        return PNG.sync.read(await page.screenshot({ scale:"css", path: path.join(results, id + "-" + label + ".png") }));
    };
    if (fallback) await page.addInitScript(() => {
        const original = HTMLCanvasElement.prototype.getContext;
        HTMLCanvasElement.prototype.getContext = function (kind, ...args) {
            return kind === "webgl2" ? null : original.call(this, kind, ...args);
        };
    });
    if (recovery) {
        await page.addInitScript(off=>{
            if (off) window.AudioContext = window.webkitAudioContext = undefined;
            const poll = setInterval(()=>{
                if (!(globalThis.aegoGame?.frames() >= 10)) return;
                clearInterval(poll);
                console.info("STORY_BOOT "+JSON.stringify({activated:navigator.userActivation.hasBeenActive,
                    label:document.getElementById("mute").title,audio:window.aegoAudioStats && JSON.parse(aegoAudioStats())}));
            },50);
        },silent);
    }
    // A browser evaluation can count as activation. Reach a real frame before sending any commands.
    const boot = recovery && page.waitForEvent("console",{predicate:m=>m.text().startsWith("STORY_BOOT "),timeout:90000});
    await page.goto("http://127.0.0.1:" + server.address().port + "/");
    const initial = boot && JSON.parse((await boot).text().slice(11));
    if (initial) {
        assert.equal(initial.activated,false);
        if (!silent) {
            assert.equal(initial.label,"Enable sound");
            assert.equal(initial.audio.running,false);
        }
    }
    await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 10, null, { timeout: 60000 });
    const canvas = page.locator("canvas[data-aego]").first();
    const info = await canvas.evaluate(c => ({
        tenFramesMs: performance.now(),
        observedFrames: aegoGame.frames(),
        backend: c.dataset.aegoRenderer || null,
        userAgent: navigator.userAgent, dpr: devicePixelRatio, visibility: document.visibilityState,
        viewport: [innerWidth,innerHeight], backing: [c.width,c.height], maxTouchPoints: navigator.maxTouchPoints,
        renderer: c.getContext("webgl2") ? "webgl2" : c.getContext("2d") ? "canvas" : "unknown"
    }));
    info.initialBytes = delivery.bytes;
    if (recovery) Object.assign(info,{silent,initial});
    assert.ok(info.initialBytes > 0 && info.tenFramesMs > 0);
    assert.equal(info.renderer, fallback ? "canvas" : "webgl2");
    assert.equal(info.visibility, "visible");
    if (release) {
        const status = multi && !fallback ? 206 : 200;
        assert.ok(archive.some(req => req.status === status && (status === 206 || req.requestedRange === multi)),
            "missing expected package transfer " + JSON.stringify(archive));
    }
    // Let the renderer notice disappear before comparing full frames for movement or resume.
    if (fallback && scenario !== "station") {
        await page.getByRole("status").filter({hasText: "Canvas 2D"}).waitFor({state: "detached", timeout: 15000});
    }
    const before = await capture("before");
    if (controls) {
        const {recording} = await import("./recording.mjs");
        const report = await recording(page,id,results);
        assert.deepEqual(errors,[]);
        assert.equal(await page.evaluate(()=>globalThis.externalCapture),undefined);
        await page.close();
        return report;
    }
    if (scenario !== "station") {
        const film = await checkExport(page, canvas, capture, before, id, info);
        assert.deepEqual(errors,[]);
        if (film) assert.equal(await page.evaluate(()=>globalThis.externalCapture),undefined);
        if (recovery) {
            assert.deepEqual(external,[]);
            Object.assign(info,{external,wasm:createHash("sha256").update(fs.readFileSync(path.join(root,"game.wasm"))).digest("hex")});
        }
        const report = {scenario, release, id, ...info, archive, film, version:browser.version()};
        console.log(JSON.stringify(report));
        await page.close();
        return report;
    }
    const ink = count(before,395,centerY(130),170,96,gold);
    assert.ok(ink > 120, "Arabic greeting missing");
    assert.ok(count(before,375,236,40,68,teal)>200, "initial marker");
    await page.context().setOffline(true);
    await captureLoss(page,capture);
    await page.mouse.click(582,centerY(355));
    assert.ok(count(await capture("right"),543,236,40,68,teal)>200, "pointer did not move the marker");
    await canvas.focus();
    await page.keyboard.press("ArrowLeft");
    await advance(page);
    await page.keyboard.press("Enter");
    assert.ok(count(await capture("left"),375,236,40,68,teal)>200, "keyboard did not move the marker");
    if (!fallback) {
        await restoreGraphics(canvas);
        assert.equal(count(await capture("restored"),395,centerY(130),170,96,gold),ink,"atlas after restoration");
    }
    await page.touchscreen.tap(480,centerY(435));
    const neutral = async () => { await advance(page); await page.mouse.move(753,266); };
    await neutral();
    const menu = await capture("menu");
    assert.ok(count(menu,410,centerY(50),140,54,white)>120, "menu title");
    const checked = count(menu,498,centerY(116),55,52,teal);
    assert.ok(checked>15, "initial check mark");
    await page.touchscreen.tap(371,centerY(142));
    const options = await capture("options");
    assert.ok(count(options,300,centerY(225),100,35,white)>count(menu,300,centerY(225),100,35,white), "dropdown missing");
    await page.touchscreen.tap(582,centerY(142));
    await neutral();
    assert.equal(count(await capture("outside"),498,centerY(116),55,52,teal),checked,"dropdown click leaked");
    await page.touchscreen.tap(582,centerY(142));
    await neutral();
    assert.equal(count(await capture("unchecked"),498,centerY(116),55,52,teal),0, "toggle");
    await page.touchscreen.tap(340,centerY(378));
    await advance(page);
    await page.touchscreen.tap(480,centerY(378));
    const after = await capture("transfer");
    assert.ok(count(after,293,centerY(355),94,44,white)>count(menu,293,centerY(355),94,44,white), "source slot not emptied");
    assert.ok(count(after,430,centerY(355),100,44,white)<count(menu,430,centerY(355),100,44,white), "destination not filled");
    await editName(page);
    await page.touchscreen.tap(480,centerY(457));
    assert.ok(count(await capture("closed"),375,236,40,68,teal)>200, "return from settings");
    if (!fallback) {
        const press = async key => { await page.keyboard.press(key); await advance(page, 2); };
        const saved = () => page.evaluate(() => Object.keys(localStorage).filter(k => k.endsWith("/profiles/default/settings.aetext")));
        await canvas.focus();
        await press("F10");
        const waitForProfile = async () => {
            await page.waitForFunction(() => globalThis.aegoGame?.menuOpen(), null, {timeout:3000});
            // The fixed buttons can overlay the profile while their zero-height parent already counts as hidden.
            await page.locator("#vpad .stick").waitFor({state:"hidden",timeout:3000});
        };
        await waitForProfile();
        const profile = await capture("profile");
        assert.ok(count(profile, 27, 420 + toolbar, 52, 74, teal) > 10, "profile must show the enabled camera effect");
        await press("Tab");
        await press("Enter");
        for (let i = 0; i < 4; ++i) await press("Tab");
        await page.evaluate(() => {
            const original = Storage.prototype.setItem;
            Storage.prototype.setItem = function (k, value) {
                if (k.endsWith("/settings.aetext")) {
                    Storage.prototype.setItem = original;
                    globalThis.aegoQuotaFailure = true;
                    throw new DOMException("Quota exhausted", "QuotaExceededError");
                }
                return original.call(this, k, value);
            };
        });
        await press("Enter");
        await capture("quota");
        assert.ok(await page.evaluate(() => globalThis.aegoQuotaFailure), "Apply did not reach profile storage");
        assert.deepEqual(await saved(), [], "failed write changed the profile");
        await press("Enter");
        assert.equal((await saved()).length, 1, "retry the retained draft");
        await press("F10");
        await page.context().setOffline(false);
        await page.reload();
        await page.waitForFunction(() => globalThis.aegoGame?.frames() >= 10, null, { timeout: 60000 });
        await canvas.focus();
        await press("F10");
        await waitForProfile();
        assert.equal(count(await capture("reopened"), 27, 420 + toolbar, 52, 74, teal), 0, "profile preference didn't survive restart");
        await press("F10");
    }
    await page.context().setOffline(true);
    const locale = await languages(page, capture);
    for (const [width,height] of [[360,800],[800,360]]) {
        await page.setViewportSize({width,height});
        const frame = await capture(String(width));
        assert.ok(count(frame,width/2-120,centerY(height/2-100),240,85,gold)>60, "resized greeting");
    }
    await relay(page,capture,fallback);
    assert.deepEqual(errors,[]);
    console.log(JSON.stringify({ id, version: browser.version(), ...info, ink, checked, locale, archive, visibilityEvent:"synthetic", touch:"Playwright" }));
    await page.close();
}

await new Promise(resolve => server.listen(0,"127.0.0.1",resolve));
try {
    for (const name of ["chromium","firefox"]) {
        const browser = name === "firefox" ?
            await firefox.launch({firefoxUserPrefs:{"media.volume_scale":"0.0","webgl.force-enabled":true,...(recovery ? {"media.autoplay.default":1,"media.autoplay.block-webaudio":true} : {})}}) :
            await chromium.launch({executablePath:process.env.CHROMIUM || "/usr/bin/chromium",args:["--mute-audio",...(recovery ? ["--autoplay-policy=document-user-activation-required"] : []),"--enable-unsafe-swiftshader","--use-angle=swiftshader"]});
        try {
            for (const fallback of [false,true]) {
                if (recovery) {
                    for (const silent of [false,true]) {
                        const raw = await run(browser,name,fallback,false,silent);
                        fs.writeFileSync(path.join(results, raw.id+".json"),JSON.stringify(raw));
                    }
                    continue;
                }
                const films = scenario === "last-signal" && process.env.AEGO_RECORD_STORY === "1";
                const only = scenario === "last-signal" && process.env.AEGO_RECORDING_ONLY === "1";
                const controls = (only || films) && await run(browser,name,fallback,true);
                if (only && !films) continue;
                const report = await run(browser,name,fallback);
                if (!films) continue;
                const hash = file => createHash("sha256").update(fs.readFileSync(file)).digest("hex");
                const id = report.id;
                const files = Object.fromEntries([".png",".webm","-muted.webm","-silent.webm","-airlock.webm"]
                    .map(suffix=>[id+suffix,hash(path.join(results,id+suffix))]));
                const game = hash(path.join(root,"game.wasm"));
                fs.writeFileSync(path.join(results,id+".json"),JSON.stringify({report,controls,files,game}));
            }
        } finally { await browser.close(); }
    }
} finally { server.close(); }
