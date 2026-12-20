import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { PNG } from "pngjs";

function media(file, sound) {
    const probe = JSON.parse(execFileSync("ffprobe", ["-v","error","-count_frames","-show_streams","-of","json",file]));
    const v = probe.streams.find(s => s.codec_type === "video");
    const a = probe.streams.find(s => s.codec_type === "audio");
    assert.ok(v && Number(v.nb_read_frames) >= 2, JSON.stringify(probe));
    assert.deepEqual([v.width,v.height],[1280,720]);
    assert.equal(!!a,sound);
    const rgb = execFileSync("ffmpeg",["-v","error","-nostdin","-i",file,"-vf","scale=320:180","-fps_mode","passthrough","-pix_fmt","rgb24","-f","rawvideo","-"],{maxBuffer:64000000});
    const size=320*180*3;
    assert.equal(rgb.length,size*Number(v.nb_read_frames));
    for (const picture of [rgb.subarray(0,size),rgb.subarray(-size)]) {
        assert.ok(picture.reduce((n,value)=>n+(value>170),0)>160&&picture.some(v=>v<45),"empty first or last picture");
    }
    let peak = 0;
    if (a) {
        const pcm = execFileSync("ffmpeg",["-v","error","-nostdin","-i",file,"-map","0:a:0","-f","s16le","-"],{maxBuffer:16000000});
        for (let i=0;i<pcm.length;i+=2) peak=Math.max(peak,Math.abs(pcm.readInt16LE(i)));
        assert.ok(peak>=30,"game mix is silent");
    }
    return {codec:v.codec_name,frames:+v.nb_read_frames,audio:a?.codec_name,peak};
}

export async function recording(page, id, results) {
    const btn = key => page.locator("#record-"+key);
    const click = async key => btn(key).click({timeout:12000});
    const report = () => page.evaluate(()=>aegoRecording.status());
    const download = async extension => {
        const file = path.join(results,id+"."+extension);
        const [d] = await Promise.all([page.waitForEvent("download",{timeout:12000}),click("download")]);
        await d.saveAs(file);
        assert.equal(path.extname(d.suggestedFilename()),"."+extension);
        return file;
    };
    await click("panel");
    await click("shot");
    await btn("download").waitFor({timeout:12000});
    const png = PNG.sync.read(fs.readFileSync(await download("png")));
    assert.ok(png.width>100 && png.height>100 && png.data.some((v,i)=>i%4!==3&&v>145));
    if (await page.evaluate(()=>aegoAudioMute())) await page.locator("#mute").click();
    await page.mouse.click(40,120);
    await page.waitForFunction(()=>JSON.parse(aegoAudioStats()).running,null,{timeout:12000});
    await click("start");
    assert.ok((await report()).active,await btn("status").textContent());
    await page.waitForFunction(()=>aegoRecording.status().frames>=3,null,{timeout:12000});
    await click("pause");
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
    await click("panel");
    console.log(JSON.stringify({recording:id,stats,details}));
}
