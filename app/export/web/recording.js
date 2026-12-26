"use strict";

(() => {
    const element = id => document.getElementById("record-" + id);
    const host = document.getElementById("aego-record");
    const game = document.getElementById("game");
    const panel = element("panel"), controls = element("controls"), link = element("download");
    const sound = element("sound"), status = element("status");
    const ru = navigator.language.toLowerCase().startsWith("ru");
    const tr = (en, local) => ru ? local : en;
    const byteLimit = 96 * 1024 * 1024;
    const durationLimit = 180;
    const unavailable = tr("This browser cannot encode WebM. PNG is available.", "Этот браузер не может записать WebM. Доступен PNG.");
    const interrupted = tr("Capture interrupted", "Запись прервана");
    const idle = tr("Game only · WebM · up to 3 min", "Только игра · WebM · до 3 мин");
    const userAction = tr("Use a game recording button to start.", "Запустите запись кнопкой в игре.");
    const waitAudio = tr("Enable game audio first or turn off sound recording.", "Включите звук игры или выключите запись звука.");
    const startingAudio = tr("Audio is starting. Try again when playback begins.", "Звук запускается. Повторите, когда начнётся воспроизведение.");
    const empty = tr("No complete frames", "Нет готовых кадров");
    const expired = tr("Capture timed out", "Время ожидания истекло");
    let output = null, active = null, still = null, url = "", last = null;
    panel.title = tr("Game recording", "Запись игры");
    panel.setAttribute("aria-label", panel.title);
    element("sound-label").textContent = tr("Sound", "Звук");
    element("shot").querySelector("span").textContent = tr("PNG snapshot", "Снять PNG");
    element("start").querySelector("span").textContent = tr("Record", "Записать");
    element("stop").querySelector("span").textContent = tr("Finish", "Завершить");
    element("cancel").querySelector("span").textContent = tr("Discard", "Отменить");
    panel.onclick = () => {
        controls.hidden = !controls.hidden;
        panel.setAttribute("aria-expanded", String(!controls.hidden));
        if (controls.hidden) game.focus();
    };
    function message(text) {
        status.textContent = text;
    }
    function refresh() {
        const running = !!active, busy = running || !!still;
        sound.disabled = busy;
        element("shot").disabled = busy;
        element("start").hidden = running;
        element("start").disabled = busy || !mime(sound.checked);
        element("stop").hidden = element("cancel").hidden = element("pause").hidden = !running;
        element("stop").disabled = element("pause").disabled = !!active?.ending;
        element("pause").classList.toggle("paused", !!active?.manual);
        element("pause").querySelector("span").textContent = active?.manual ? tr("Resume","Продолжить") : tr("Pause","Пауза");
        if (!busy) message(mime(sound.checked) ? idle : unavailable);
    }
    function mime(audio) {
        if (!game.captureStream || !globalThis.MediaRecorder) return "";
        return [audio ? "video/webm;codecs=vp8,opus" : "video/webm;codecs=vp8", "video/webm"]
            .find(type => MediaRecorder.isTypeSupported(type)) || "";
    }
    function gesture() {
        if (navigator.userActivation && !navigator.userActivation.isActive) throw Error(userAction);
        if (active || still || document.hidden || host.hidden) throw Error(interrupted);
    }
    function unlink() {
        if (url) URL.revokeObjectURL(url);
        url = "";
        link.removeAttribute("href");
        link.hidden = true;
    }
    function publish(blob, extension) {
        unlink();
        url = URL.createObjectURL(blob);
        link.href = url;
        link.download = "aego-" + Date.now() + "." + extension;
        link.querySelector("span").textContent = tr("Save ", "Сохранить ") + extension.toUpperCase();
        link.hidden = false;
        message(tr("Ready", "Готово") + " · " + (blob.size / 1048576).toFixed(2) + " MiB");
    }
    function buffer(width, height) {
        const layer = document.createElement("canvas");
        layer.width = width;
        layer.height = height;
        const ctx = layer.getContext("2d", {alpha:false});
        if (!ctx) throw Error(interrupted);
        return {layer, ctx};
    }
    function copy(target) {
        const w = game.width, h = game.height;
        if (!w || !h) throw Error(empty);
        const {width, height} = target.layer;
        const scale = Math.min(width/w, height/h);
        const dw = Math.round(w*scale), dh = Math.round(h*scale);
        target.ctx.fillStyle = "#000";
        target.ctx.fillRect(0,0,width,height);
        target.ctx.drawImage(game, (width-dw)>>1, (height-dh)>>1, dw, dh);
    }
    function endStill(s, data, error) {
        if (still !== s) return;
        still = null;
        clearTimeout(s.timer);
        refresh();
        if (error || !data?.size) message(error?.message || empty);
        else publish(data, "png");
    }
    function snapshot() {
        gesture();
        if (!game.width || !game.height || game.width > 4096 || game.height > 4096) throw Error(empty);
        const s = buffer(game.width,game.height);
        s.timer = setTimeout(() => endStill(s,null,Error(expired)),8000);
        still = s;
        refresh();
    }
    function elapsed(s, now) {
        return s.elapsed + (s.paused || s.ending ? 0 : Math.max(0, now-s.since));
    }
    function stats(s) {
        return {width:s.layer.width, height:s.layer.height, frames:s.frames, missed:s.missed, audio:!!s.audio,
            bytes:s.bytes, seconds:elapsed(s,performance.now())/1000, paused:s.paused, reason:s.reason};
    }
    function detach(s) {
        clearTimeout(s.timeout);
        clearInterval(s.tick);
        if (s.audio) {
            try { s.tap.disconnect(s.audio); } catch {}
            for (const track of s.audio.stream.getTracks()) track.stop();
        }
        for (const track of s.stream?.getTracks() ?? []) track.stop();
        s.layer.width = s.layer.height = 0;
    }
    // Some MediaRecorder builds timestamp distinct VP8 pictures in the same millisecond.
    async function distinctFrames(movie, cancelled) {
        const tracks = new Map();
        const pieces = [];
        let offset = 0, start = 0, cluster, headers, base;
        while (offset < movie.size) {
            // Read headers only. Skip compressed payloads without copying the recording into JS memory.
            if (!headers || offset + 32 > base + headers.byteLength && base + headers.byteLength < movie.size) {
                if (cancelled()) return movie;
                base = offset;
                headers = new DataView(await movie.slice(base, base + 262144).arrayBuffer());
            }
            let pos = offset - base;
            function vint(id = false) {
                const lead = headers.getUint8(pos++);
                const n = Math.clz32(lead) - 23;
                if (n > (id ? 4 : 8)) throw Error(interrupted);
                let value = id ? lead : lead & (255 >> n);
                let unknown = !id && value === (255 >> n);
                for (let i = 1; i < n; i++) {
                    const byte = headers.getUint8(pos++);
                    value = value * 256 + byte;
                    unknown = unknown && byte === 255;
                }
                return unknown ? -1 : value;
            }
            const id = vint(true), size = vint();
            const data = base + pos;
            if (size > movie.size - data) return movie;
            if (id === 0x18538067 || id === 0x1549a966 || id === 0x1f43b675) {
                cluster = undefined;
                offset = data;
                continue;
            }
            if (size < 0 || id === 0xbf) return movie; // Unknown extent or CRC.
            offset = data + size;
            if (id === 0xe7 || id === 0x2ad7b1) {
                if (!size || size > 6) return movie;
                let value = 0;
                for (let i = 0; i < size; i++) value = value * 256 + headers.getUint8(pos++);
                if (id === 0xe7) cluster = value;
                else if (value !== 1000000) return movie;
            }
            if (id !== 0xa3 || cluster === undefined) continue;
            const track = vint();
            if (track <= 0 || base + pos + 3 >= offset) return movie;
            const time = headers.getInt16(pos), pts = cluster + time;
            const last = tracks.get(track);
            if (last && pts < last.original) return movie;
            const output = last ? Math.max(last.output + 1, pts) : pts;
            tracks.set(track, {original: pts, output});
            if (output !== pts) {
                const next = output - cluster;
                if (next > 32767 || pieces.length >= 4096) return movie;
                pieces.push(movie.slice(start, base + pos), Uint8Array.of(next >> 8, next));
                start = base + pos + 2;
            }
        }
        if (!pieces.length) return movie;
        pieces.push(movie.slice(start));
        return new Blob(pieces, {type: movie.type});
    }
    async function finalize(s) {
        if (active !== s) return;
        if (!s.ending || !s.frames || !s.bytes) return complete(s, s.ending ? Error(empty) : Error(interrupted));
        const movie = new Blob(s.parts, {type: s.encoder.mimeType});
        let result;
        try { result = await distinctFrames(movie, () => active !== s); }
        catch { return complete(s, Error(interrupted)); }
        complete(s, null, result);
    }
    function complete(s, error, movie) {
        if (active !== s) return;
        active = null;
        const encoder = s.encoder;
        if (encoder) {
            encoder.onstop = encoder.ondataavailable = encoder.onerror = null;
            if (encoder.state !== "inactive") {
                try { encoder.stop(); } catch {}
            }
        }
        last = stats(s);
        detach(s);
        refresh();
        if (error) message(error.message);
        else {
            publish(movie, "webm");
            if (s.reason) message(status.textContent + " · " + s.reason);
        }
        s.parts.length = 0;
    }
    function finish(reason = "") {
        const s = active;
        if (!s || s.ending) return;
        s.elapsed = elapsed(s,performance.now());
        s.ending = true;
        s.reason = reason;
        clearInterval(s.tick);
        refresh();
        message(tr("Finishing…","Завершение…"));
        s.timeout = setTimeout(()=>complete(s, Error(expired)),10000);
        try { s.encoder.stop(); } catch (e) { complete(s,e); }
    }
    function cancel() {
        if (still) endStill(still,null,Error(interrupted));
        if (active) complete(active,Error(tr("Discarded","Запись отменена")));
    }
    function update(s) {
        if (s!==active || s.ending) return;
        const time = elapsed(s,performance.now());
        if (time >= s.limit) return finish(tr("Time limit","Лимит времени"));
        if (s.audio && s.tap.context.state==="closed") return finish(interrupted);
        const text = s.paused ? tr("Paused","Пауза") : "REC";
        message(text + " · " + (time/1000).toFixed(1) + " s · " + (s.bytes/1048576).toFixed(1)
            + " MiB · " + tr("Missed ","Пропуски ") + s.missed);
    }
    function pause(manual) {
        const s=active;
        if (!s || s.ending) return;
        s.manual=manual;
        const paused=manual || document.hidden;
        if (paused===s.paused) return;
        const now=performance.now();
        try {
            if (paused) {
                s.elapsed=elapsed(s,now);
                s.encoder.pause();
            } else {
                s.since=now;
                s.encoder.resume();
                s.next=Math.max(s.next,s.elapsed+s.period);
            }
            s.paused=paused;
            refresh();
            update(s);
        } catch(e) { complete(s,e); }
    }
    function start({width=1280,height=720,fps=30,seconds=durationLimit,audio=true}={}) {
        gesture();
        if (![width,height,fps,seconds].every(Number.isInteger) || width<16 || height<16 || width>1920 || height>1080 ||
                fps<1 || fps>60 || seconds<1 || seconds>durationLimit || typeof audio!=="boolean") throw RangeError("16×16 … 1920×1080 · 1…60 FPS · 1…180 s");
        const type=mime(audio);
        if (!type) throw Error(unavailable);
        if (audio) {
            if (!output || output.context.state !== "running") throw Error(waitAudio);
            // A running AudioContext can precede the first mixer block, especially with an audio worker.
            const stats = globalThis.aegoAudioStats && JSON.parse(globalThis.aegoAudioStats());
            if (!stats?.running || !(stats.consumed > 0)) throw Error(startingAudio);
        }
        const s={...buffer(width,height),tap:output,parts:[],frames:0,missed:0,bytes:0,limit:seconds*1000,
            elapsed:0,since:performance.now(),period:1000/fps,next:0,available:0,manual:false,paused:false,reason:""};
        active=s;
        try {
            // Request only frames the game has finished copying. An independent capture timer
            // can deliver the old and new pictures together across a recording pause.
            s.stream=s.layer.captureStream(0);
            const [track]=s.stream.getVideoTracks();
            if (typeof track?.requestFrame==="function") s.video=track;
            else {
                track?.stop();
                s.stream=s.layer.captureStream(fps);
            }
            if (audio) {
                s.audio=s.tap.context.createMediaStreamDestination();
                s.tap.connect(s.audio);
                for (const track of s.audio.stream.getAudioTracks()) s.stream.addTrack(track);
            }
            if (!s.stream.getVideoTracks().length || (audio&&!s.stream.getAudioTracks().length)) throw Error(interrupted);
            const encoder=s.encoder=new MediaRecorder(s.stream,{mimeType:type,videoBitsPerSecond:4000000});
            encoder.ondataavailable=e=>{
                if (active!==s || !e.data.size) return;
                if (s.bytes+e.data.size>byteLimit) return complete(s,Error(tr("File too large","Слишком большой файл")));
                s.bytes+=e.data.size;
                s.parts.push(e.data);
                if (s.bytes>=byteLimit-8388608) finish(tr("Size limit","Лимит размера"));
            };
            encoder.onerror=e=>complete(s,e.error || Error(interrupted));
            encoder.onstop=()=>finalize(s);
            encoder.start(500);
            s.tick=setInterval(()=>update(s),250);
            refresh();
            update(s);
        } catch(e) { complete(s,e);throw e; }
    }

    // WebGL's default buffer may be discarded after presentation. Copy only on the engine's frame boundary.
    game.aegoCaptureFrame=()=>{
        if (host.hidden) host.hidden=false;
        if (still && !still.queued) {
            const s=still;
            s.queued=true;
            try {
                copy(s);
                s.layer.toBlob(blob=>endStill(s,blob),"image/png");
            } catch(e) { endStill(s,null,e); }
        }
        const s=active;
        if (!s || s.paused || s.ending) return;
        const time=elapsed(s,performance.now());
        if (time<s.next) return;
        const late=Math.floor((time-s.next)/s.period);
        s.missed+=late;
        s.next+=(1+late)*s.period;
        // A delayed copy can land just before another deadline. Do not submit both images in the same WebM time slot.
        if (time<s.available) { s.missed++; return; }
        try {
            copy(s);
            s.video?.requestFrame();
            s.available=elapsed(s,performance.now())+s.period/2;
            s.frames++;
        } catch(e) { complete(s,e); }
    };
    globalThis.aegoRecordingOutput=gain=>{
        if (active?.audio && output!==gain) finish(interrupted);
        output=gain;
    };
    globalThis.aegoRecording=Object.freeze({start,snapshot,stop:()=>finish(),cancel,pause:()=>pause(true),resume:()=>pause(false),
        status:()=>({active:!!active, ...(active?stats(active):last),ready:!!url})});
    sound.onchange=refresh;
    for (const [name,fn] of Object.entries({shot:snapshot,start:()=>start({audio:sound.checked}),stop:()=>finish(),cancel,pause:()=>pause(!active?.manual)})) {
        element(name).onclick=()=>{
            try { fn(); } catch(e) { message(e.message); }
            game.focus();
        };
    }
    document.addEventListener("visibilitychange",()=>pause(!!active?.manual));
    game.addEventListener("webglcontextlost",()=>{if(active)finish(interrupted);if(still)endStill(still,null,Error(interrupted));});
    window.addEventListener("pagehide",()=>{cancel();unlink();});
    refresh();
})();
