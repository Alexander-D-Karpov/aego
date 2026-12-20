// Compare the portable Go codec with the browser's available VP8 and Opus paths.
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { chromium, firefox } from "playwright-core";

const root = fs.realpathSync(process.argv[2]);
const expected = createHash("sha256").update(fs.readFileSync(path.join(root, "native.mkv"))).digest("hex");
const mime = new Map([["/wasm_exec.js", "text/javascript"], ["/movie.wasm", "application/wasm"],
    ["/independent.mkv", "video/matroska"], ["/independent.webm", "video/webm"]]);
const server = http.createServer((req, res) => {
    if (req.url === "/") {
        res.setHeader("Content-Type", "text/html");
        return res.end('<button>Play</button><canvas width="160" height="90"></canvas><script src="/wasm_exec.js"></script>');
    }
    if (!mime.has(req.url)) return res.writeHead(404).end();
    res.setHeader("Content-Type", mime.get(req.url));
    res.end(fs.readFileSync(path.join(root, req.url)));
});

async function inspect() {
    const ac = new AudioContext({sampleRate:48000});
    const resume = ac.resume();
    const video = document.createElement("video");
    video.src = "/independent.webm";
    video.playsInline = true;
    video.preload = "auto";
    document.body.append(video);
    const audio = ac.createMediaElementSource(video);
    const detector = ac.createScriptProcessor(1024,2,2);
    let peak = 0;
    detector.onaudioprocess = e => {
        for (const x of e.inputBuffer.getChannelData(0)) peak = Math.max(peak,Math.abs(x));
    };
    audio.connect(detector).connect(ac.destination);
    const play = video.play().catch(e => e);
    const result = {secure:isSecureContext, media:video.canPlayType('video/webm;codecs="vp8,opus"')};
    const canvas = document.querySelector("canvas");
    const ctx = canvas.getContext("2d", {willReadFrequently:true});
    const sleep = ms => new Promise(resolve => setTimeout(resolve,ms));
    async function attempt(key, run) {
        let id;
        try {
            result[key] = await Promise.race([run(),new Promise((_,reject) => {id = setTimeout(()=>reject(Error("timeout")),6000)})]);
        } catch(e) {result[key]={error:e.message};}
        finally {clearTimeout(id);}
    }
    await resume;
    try {
        await attempt("video",async () => {
            const err = await play;
            if (err) throw err;
            const presented = await new Promise(resolve => {
                if (video.requestVideoFrameCallback) video.requestVideoFrameCallback((_,m)=>resolve(m.presentedFrames));
                else video.ontimeupdate = ()=>resolve("timeupdate");
            });
            ctx.drawImage(video,0,0);
            const colors = new Set(new Uint32Array(ctx.getImageData(0,0,160,90).data.buffer)).size;
            if (!video.ended) await new Promise(resolve => {video.onended = resolve;});
            return {presented, colors,peak,width:video.videoWidth,height:video.videoHeight};
        });
        video.pause();
        audio.disconnect();
        detector.disconnect();
        await attempt("webCodecsVideo",async () => {
            const cfg = {codec:"vp8",width:160,height:90,bitrate:100000,framerate:30};
            if (!(await VideoEncoder.isConfigSupported(cfg)).supported || !(await VideoDecoder.isConfigSupported(cfg)).supported) return {supported:false};
            let decoded = 0, encoded = 0, error;
            const decoder = new VideoDecoder({output(frame){decoded++;frame.close();},error:e=>error=e.message});
            const encoder = new VideoEncoder({output(chunk){encoded++;decoder.decode(chunk);},error:e=>error=e.message});
            try {
                decoder.configure({codec:cfg.codec});
                encoder.configure(cfg);
                for(let i=0;i<3;i++){
                    ctx.fillStyle = i===1?"orange":"blue";
                    ctx.fillRect(0,0,160,90);
                    const frame=new VideoFrame(canvas,{timestamp:Math.round(i*1e6/30)});
                    try{encoder.encode(frame,{keyFrame:i===0});}finally{frame.close();}
                }
                await encoder.flush();
                await decoder.flush();
                return {encoded,decoded,error};
            } finally {
                if(encoder.state!=="closed")encoder.close();
                if(decoder.state!=="closed")decoder.close();
            }
        });
        await attempt("webCodecsAudio",async () => {
            const cfg={codec:"opus",numberOfChannels:2,sampleRate:48000};
            if (!(await AudioEncoder.isConfigSupported(cfg)).supported || !(await AudioDecoder.isConfigSupported(cfg)).supported) return {supported:false};
            let encoded=0, decoded=0, error, maxSample=0;
            const decoder=new AudioDecoder({output(a){
                const data = new Float32Array(a.numberOfFrames);
                a.copyTo(data,{planeIndex:0,format:"f32-planar"});
                for(const x of data)maxSample=Math.max(maxSample,Math.abs(x));
                decoded+=a.numberOfFrames;
                a.close();
            },error:e=>error=e.message});
            const encoder=new AudioEncoder({output(chunk,meta){
                if(meta.decoderConfig)decoder.configure(meta.decoderConfig);
                encoded++;
                decoder.decode(chunk);
            },error:e=>error=e.message});
            try{
                encoder.configure(cfg);
                for(let i=0;i<5;i++){
                    const data=new Float32Array(1920);
                    if(i===1)data[0]=0.6;
                    const a=new AudioData({format:"f32",timestamp:i*20000,numberOfChannels:2,numberOfFrames:960,sampleRate:48000,data});
                    try{encoder.encode(a);}finally{a.close();}
                }
                await encoder.flush();
                await decoder.flush();
                return {encoded,decoded,maxSample,error};
            }finally{
                if(encoder.state!=="closed")encoder.close();
                if(decoder.state!=="closed")decoder.close();
            }
        });
        const go = new Go();
        const file = await WebAssembly.instantiateStreaming(fetch("/movie.wasm"),go.importObject);
        const task = go.run(file.instance);
        task.catch(e=>console.error(e));
        const input = new Uint8Array(await (await fetch("/independent.mkv")).arrayBuffer());
        const frames = [];
        const sound = ac.createBuffer(2,48000,48000);
        const bytes = probeMovie(input,(i,pic,pcm)=>{
            frames.push(new ImageData(new Uint8ClampedArray(pic),160,90));
            const samples=new DataView(pcm.buffer,pcm.byteOffset,pcm.byteLength);
            for(let ch=0;ch<2;ch++){
                const dst = sound.getChannelData(ch);
                for(let j=0;j<1600;j++)dst[i*1600+j]=samples.getInt16((j*2+ch)*2,true)/32768;
            }
        });
        if (typeof bytes==="string")throw Error(bytes);
        const hash=await crypto.subtle.digest("SHA-256",bytes);
        result.go={frames:frames.length,impulse:sound.getChannelData(0)[4800],hash:Array.from(new Uint8Array(hash),x=>x.toString(16).padStart(2,"0")).join("")};
        const stream = ac.createMediaStreamDestination();
        const player=ac.createBufferSource();
        player.buffer=sound;
        player.connect(stream);
        player.connect(ac.destination);
        const type = 'video/webm;codecs=vp8,opus';
        const chunks=[];
        let capture,recorder,stopped;
        try {
            if (globalThis.MediaRecorder?.isTypeSupported(type)){
                capture=canvas.captureStream(30);
                for(const track of stream.stream.getAudioTracks())capture.addTrack(track);
                recorder=new MediaRecorder(capture,{mimeType:type});
                recorder.ondataavailable=e=>{if(e.data.size)chunks.push(e.data);};
                stopped=new Promise(resolve=>{recorder.onstop=resolve;});
                recorder.start();
            }
        } catch(e){result.recorder={error:e.message};}
        try{
            const start=ac.currentTime+.04;
            player.start(start);
            const seen = new Set();
            for (let i=0;i<frames.length;i++) {
                await sleep(Math.max(0,1000*(start+i/30-ac.currentTime)));
                ctx.putImageData(frames[i],0,0);
                seen.add(ctx.getImageData(80,85,1,1).data.join(","));
            }
            await sleep(120);
            result.go.colors=seen.size;
            result.go.clock=ac.currentTime-start;
            if(recorder?.state==="recording"){
                recorder.stop();
                await attempt("recorder",async()=>{
                    await stopped;
                    const blob = new Blob(chunks,{type:recorder.mimeType});
                    const b=new Uint8Array(await blob.arrayBuffer());
                    if (b.length>4*1024*1024)throw Error("oversized output");
                    let encoded="";
                    for(let i=0;i<b.length;i+=8192)encoded+=String.fromCharCode(...b.subarray(i,i+8192));
                    globalThis.webm=btoa(encoded);
                    return {bytes:blob.size,type:blob.type,chunks:chunks.length};
                });
            }
        }finally{
            if(recorder?.state==="recording")recorder.stop();
            for(const track of capture?.getTracks()||[])track.stop();
            for(const track of stream.stream.getTracks())track.stop();
            player.disconnect();
        }
        return result;
    }finally{
        video.pause();
        video.remove();
        await ac.close();
    }
}

await new Promise(resolve=>server.listen(0,"127.0.0.1",resolve));
try {
    for (const name of ["chromium","firefox"]) {
        const browser=name==="chromium"?await chromium.launch({executablePath:process.env.CHROMIUM || "/usr/bin/chromium",args:["--mute-audio"]}):
            await firefox.launch({firefoxUserPrefs:{"media.volume_scale":"0.0"}});
        try {
            const page=await browser.newPage();
            page.on("pageerror",e=>console.error(name,e.message));
            await page.goto("http://127.0.0.1:"+server.address().port);
            await page.addScriptTag({content:"document.querySelector('button').onclick=()=>{globalThis.done=("+inspect.toString()+")();}"});
            await page.click("button");
            const report=await page.evaluate(()=>globalThis.done);
            const webm=await page.evaluate(()=>globalThis.webm);
            if(webm)fs.writeFileSync(path.join(root,name+".webm"),Buffer.from(webm,"base64"),{flag:"wx"});
            console.log(JSON.stringify({name,version:browser.version(),...report}));
            assert.equal(report.go.hash,expected);
            assert.equal(report.go.frames,30);
            assert.ok(report.go.impulse>0.1 && report.go.clock>=1 && report.go.colors>1);
        } finally {await browser.close();}
    }
} finally { server.close(); }
