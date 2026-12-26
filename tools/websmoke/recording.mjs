import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { PNG } from "pngjs";

export function media(file, sound, muted = false, seconds, inspect) {
    const probe = JSON.parse(execFileSync("ffprobe", ["-v","error","-count_frames","-show_streams","-of","json",file]));
    const v = probe.streams.find(s => s.codec_type === "video");
    const a = probe.streams.find(s => s.codec_type === "audio");
    assert.ok(v && Number(v.nb_read_frames) >= 2, JSON.stringify(probe));
    assert.deepEqual([v.width,v.height],[1280,720]);
    assert.equal(!!a,sound);
    const packets = JSON.parse(execFileSync("ffprobe", ["-v","error","-show_entries","packet=stream_index,pts","-of","json",file]));
    const last = new Map();
    for (const {stream_index: stream, pts} of packets.packets) {
        assert.ok(Number.isSafeInteger(pts) && pts > (last.get(stream) ?? -Infinity), "unordered presentation times in " + file);
        last.set(stream, pts);
    }
    assert.ok(last.has(v.index) && (!a || last.has(a.index)), "missing stream timestamps");
    // Give the raw RGB pipe a unique counter per decoded image after checking source timestamps.
    const rgb = execFileSync("ffmpeg",["-v","error","-nostdin","-i",file,"-vf","scale=320:180,settb=1/30,setpts=N","-enc_time_base","1:30","-fps_mode","passthrough","-pix_fmt","rgb24","-f","rawvideo","-"],{maxBuffer:64000000});
    const size=320*180*3;
    assert.equal(rgb.length,size*Number(v.nb_read_frames));
    for (const picture of [rgb.subarray(0,size),rgb.subarray(-size)]) {
        assert.ok(picture.reduce((n,value)=>n+(value>170),0)>160&&picture.some(v=>v<45),"empty first or last picture");
    }
    if (inspect) for (let at=0; at<rgb.length; at+=size) inspect(rgb.subarray(at,at+size),at/size);
    let peak = 0, firstPeak = 0, lastPeak = 0, audioSeconds;
    if (a) {
        const pcm = execFileSync("ffmpeg",["-v","error","-nostdin","-i",file,"-map","0:a:0","-f","s16le","-"],{maxBuffer:16000000});
        for (let i=0;i<pcm.length;i+=2) {
            const level = Math.abs(pcm.readInt16LE(i));
            peak=Math.max(peak,level);
            if (i<pcm.length/4) firstPeak=Math.max(firstPeak,level);
            if (i>=pcm.length*3/4) lastPeak=Math.max(lastPeak,level);
        }
        audioSeconds = pcm.length / (2*a.channels*Number(a.sample_rate));
        if (seconds) assert.ok(Math.abs(audioSeconds-seconds)<0.5, "PCM "+audioSeconds+"s vs active clock "+seconds+"s");
        assert.ok(pcm.length>=4096,"missing audio packets");
        if (muted) assert.ok(peak<=3,"muted mix leaked into the recording, peak "+peak);
        else assert.ok(peak>=30,"game mix is silent");
    }
    return {codec:v.codec_name,frames:+v.nb_read_frames,audio:a?.codec_name,peak,firstPeak,lastPeak,audioSeconds};
}

export async function recording(page, id, results) {
    const btn = key => page.locator("#record-"+key);
    const click = async key => btn(key).click({timeout:12000});
    const report = () => page.evaluate(()=>aegoRecording.status());
    const download = async (extension, suffix="") => {
        const file = path.join(results,id+suffix+"."+extension);
        const [d] = await Promise.all([page.waitForEvent("download",{timeout:12000}),click("download")]);
        await d.saveAs(file);
        assert.equal(path.extname(d.suggestedFilename()),"."+extension);
        return file;
    };
    const icon = async key => {
        const shape = btn(key).locator("svg:visible path");
        assert.equal(await shape.count(),1,key+" icon");
        return shape.evaluate(p=>{
            const {width,height}=p.getBBox();
            if (width<6 || height<6) throw Error("empty button path");
            return p.getAttribute("d");
        });
    };
    await click("panel");
    const shapes = [await icon("panel"),await icon("shot"),await icon("start")];
    await click("shot");
    await btn("download").waitFor({timeout:12000});
    shapes.push(await icon("download"));
    const png = PNG.sync.read(fs.readFileSync(await download("png")));
    assert.ok(png.width>100 && png.height>100 && png.data.some((v,i)=>i%4!==3&&v>145));
    if (await page.evaluate(()=>aegoAudioMute())) await page.locator("#mute").click();
    await page.mouse.click(40,120);
    await page.waitForFunction(() => {
        const audio = JSON.parse(aegoAudioStats());
        return audio.running && audio.consumed > 0;
    },null,{timeout:12000});
    await click("start");
    assert.ok((await report()).active,await btn("status").textContent());
    await page.waitForFunction(()=>aegoRecording.status().frames>=3,null,{timeout:12000});
    shapes.push(await icon("pause"),await icon("cancel"),await icon("stop"));
    await click("pause");
    shapes.push(await icon("pause"));
    assert.equal(new Set(shapes).size,8);
    await page.screenshot({path:path.join(results,id+"-paused.png")});
    const paused=await report();
    assert.equal(paused.paused,true);
    await page.waitForTimeout(400);
    assert.deepEqual((await report()).frames,paused.frames);
    assert.equal((await report()).seconds,paused.seconds);
    await page.setViewportSize({width:800,height:550});
    await click("pause");
    await page.waitForFunction(n=>aegoRecording.status().frames>=n+4,paused.frames,{timeout:15000});
    await page.waitForTimeout(700);
    await click("stop");
    await page.waitForFunction(()=>!aegoRecording.status().active,null,{timeout:15000});
    const stats=await report();
    assert.ok(stats.ready&&stats.bytes>0,await btn("status").textContent());
    const webm = await download("webm");
    assert.equal(fs.statSync(webm).size,stats.bytes);
    const details=media(webm,true);
    await click("sound");
    await click("start");
    await page.waitForFunction(()=>aegoRecording.status().frames>=2,null,{timeout:12000});
    await click("cancel");
    assert.equal((await report()).active,false);
    assert.equal(await btn("download").getAttribute("download")!==null,true);
    assert.equal((await report()).ready,true);
    const waitForEnd = async () => {
        await page.waitForFunction(()=>!aegoRecording.status().active,null,{timeout:15000});
        const final = await report();
        assert.ok(final.ready && final.bytes>0,await btn("status").textContent());
        return final;
    };
    const begin = async () => {
        await click("start");
        assert.ok((await report()).active,await btn("status").textContent());
        await page.waitForFunction(()=>aegoRecording.status().frames>=5,null,{timeout:12000});
    };
    await begin();
    // Check the host's visibility policy separately from browser tab scheduling.
    const visibility = hidden => page.evaluate(value=>{
        if (value) Object.defineProperty(document,"hidden",{value:true,configurable:true});
        else delete document.hidden;
        document.dispatchEvent(new Event("visibilitychange"));
    },hidden);
    await visibility(true);
    const held = await report();
    assert.equal(held.paused,true);
    await page.waitForTimeout(400);
    assert.equal((await report()).seconds,held.seconds);
    await visibility(false);
    await page.waitForFunction(n=>!aegoRecording.status().paused&&aegoRecording.status().frames>=n+6,held.frames,{timeout:15000});
    await page.waitForTimeout(500);
    await click("stop");
    const silent = await waitForEnd();
    assert.equal(silent.audio,false);
    const videoOnly = media(await download("webm","-silent"),false);

    await click("sound");
    await page.locator("#mute").click();
    await page.waitForFunction(()=>aegoAudioMute()===true);
    await page.waitForTimeout(450);
    await begin();
    await page.waitForTimeout(800);
    await click("stop");
    const muted = await waitForEnd();
    assert.equal(muted.audio,true);
    const mutedMix = media(await download("webm","-muted"),true,true);
    await page.locator("#mute").click();
    const previous=await btn("download").getAttribute("href");
    await page.evaluate(()=>{ aegoRecording.start({audio:false}); aegoRecording.stop(); aegoRecording.cancel(); });
    assert.equal((await report()).active,false);
    assert.equal(await btn("download").getAttribute("href"),previous);
    await click("panel");
    const summary = {recording:id,stats,details,videoOnly,mutedMix,icons:shapes.length,visibility:"synthetic"};
    console.log(JSON.stringify(summary));
    return summary;
}

export async function recordedArchive(page,id,results) {
    await page.evaluate(()=>aegoRecording.stop());
    await page.waitForFunction(()=>!aegoRecording.status().active,null,{timeout:15000});
    const status=await page.evaluate(()=>aegoRecording.status());
    assert.ok(status.ready && status.audio && !status.reason,JSON.stringify(status));
    await page.locator("#record-panel").click();
    const movie=path.join(results,id+"-airlock.webm");
    const [file]=await Promise.all([page.waitForEvent("download"),page.locator("#record-download").click()]);
    await file.saveAs(movie);
    assert.equal(fs.statSync(movie).size,status.bytes);
    const observations=[];
    const decoded=media(movie,true,false,undefined,(image,index)=>{
        function count(x0,y0,x1,y1,test) {
            let hits=0;
            for(let y=y0;y<y1;y++) for(let x=x0;x<x1;x++) {
                const k=(y*320+x)*3;
                if(test(image[k],image[k+1],image[k+2])) hits++;
            }
            return hits;
        }
        const sun=count(170,56,208,82,(r,g,b)=>r>193 && g>118 && r-b>36);
        const windows=count(84,100,236,118,(r,g,b)=>r>100 && g>76 && r-b>20);
        const title=count(80,137,240,144,(r,g,b)=>Math.min(r,g,b)>133);
        if(sun>=155 && title>=35) observations.push({index,sun,windows,title});
    });
    const lit=observations.find(f=>f.windows>=25);
    const dark=lit && observations.findLast(f=>f.index>lit.index && f.windows<lit.windows/2);
    assert.ok(lit && dark,"missing powered station, caption or blackout in "+movie+" "+JSON.stringify(observations.slice(-10)));
    return {status,decoded,lit,dark};
}
