import assert from "node:assert/strict";
import {chromium,firefox} from "playwright-core";

export function* players() {
    let matched = false;
    for (const type of [chromium,firefox]) {
        for (const backend of ["canvas2d","webgl2"]) {
            const key = type.name()+"/"+backend;
            if (process.env.AEGO_EPISODE_CASE && process.env.AEGO_EPISODE_CASE!==key) continue;
            const canvas = backend==="canvas2d";
            const options = type===chromium ?
                {executablePath:process.env.CHROMIUM||"/usr/bin/chromium",args:["--mute-audio",...(canvas?["--disable-webgl"]:["--use-gl=angle","--use-angle=gl","--ignore-gpu-blocklist"])]} :
                {executablePath:process.env.FIREFOX,headless:!process.env.DISPLAY,firefoxUserPrefs:{"webgl.disabled":canvas,"webgl.force-enabled":!canvas,"media.volume_scale":"0.0"}};
            matched=true;
            yield {type,options,backend,key};
        }
    }
    assert.ok(matched,"AEGO_EPISODE_CASE matched no browser/backend");
}
