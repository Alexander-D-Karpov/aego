import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import vm from "node:vm";

const source = readFileSync(new URL("../../app/export/web/recording.js", import.meta.url), "utf8");
const segment = [0x18,0x53,0x80,0x67,0xff];
const cluster = time => [0x1f,0x43,0xb6,0x75,0xff,0xe7,0x81,time];
const block = (id, pts) => [0xa3,0x87,0x80|id,pts>>8,pts&255,0x80,0xa3,0x81,0xff];

async function record(bytes, cancel = false) {
    let saved;
    class Recorder {
        static isTypeSupported() { return true; }
        start() { this.state = "recording"; }
        stop() {
            this.state = "inactive";
            for (const part of [bytes.slice(0,13), bytes.slice(13)]) this.ondataavailable({data:new Blob([part])});
            context.done = this.onstop();
        }
    }
    const canvas = {
        width: 640, height: 360, classList: {toggle() {}}, setAttribute() {}, addEventListener() {},
        querySelector() { return {}; }, removeAttribute() {},
        getContext() { return {fillRect() {}, drawImage() {}}; },
        captureStream() { return {getTracks:()=>[], getVideoTracks:()=>[{requestFrame() {}}]}; },
    };
    const context = {
        navigator: {language:"en"}, document: {
            getElementById: id => id === "game" ? canvas : {...canvas},
            createElement: () => ({...canvas}), addEventListener() {},
        },
        window: {addEventListener() {}}, Blob, MediaRecorder: Recorder, performance,
        URL: {createObjectURL(data) { saved = data; return "blob:movie"; }},
        clearInterval, setInterval, clearTimeout, setTimeout,
    };
    vm.runInNewContext(source, context);
    const api = context.aegoRecording;
    context.aegoRecordingOutput({context:{state:"running"}});
    context.aegoAudioStats = () => JSON.stringify({running:true, consumed:0});
    assert.throws(() => api.start({audio:true}), /Audio is starting/);
    assert.equal(api.status().active, false);
    api.start({audio:false});
    canvas.aegoCaptureFrame();
    api.stop();
    if (cancel) api.cancel();
    await context.done;
    assert.equal(api.status().active, false);
    if (cancel) return assert.equal(saved, undefined);
    assert.ok(api.status().ready);
    return Buffer.from(await saved.arrayBuffer());
}

test("WebM preserves payloads, independent tracks and cluster times while separating tied frames", async () => {
    const movie = (second, third, fourth) => Buffer.from([
        ...segment, ...cluster(0), ...block(1,0), ...block(2,0), ...block(1,second),
        ...block(1,third), ...cluster(18), ...block(1,0), ...block(1,fourth), ...block(2,0), ...block(1,30),
    ]);
    const sorted = movie(1,2,1);
    assert.deepEqual(await record(movie(0,1,0)), sorted);
    assert.deepEqual(await record(sorted), sorted);
    await record(sorted, true);
});

test("WebM preserves unsupported timing and skips payloads across header buffers", async () => {
    const gap = Buffer.alloc(262130, 0xa3);
    const large = time => Buffer.concat([
        Buffer.from([...segment, 0xec,0x23,0xff,0xf2]), gap,
        Buffer.from([...cluster(0), ...block(1,42), ...block(1,time)]),
    ]);
    assert.deepEqual(await record(large(42)), large(43));
    const limit = Buffer.from([...segment, ...cluster(0), ...block(1,32767), ...block(1,32767)]);
    assert.deepEqual(await record(limit), limit);
});
