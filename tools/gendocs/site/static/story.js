"use strict";

(() => {
    const cards = document.querySelectorAll("section[data-lesson]");
    if (!cards.length) return;
    const ru = document.documentElement.lang.startsWith("ru");
    const tr = (en, localized) => ru ? localized : en;
    const playText = tr("Play", "Воспроизвести");
    const unlock = tr("Enable sound", "Включить звук");
    const resetText = tr("Ready", "Готово");
    const clock = ms => (ms / 1000).toFixed(2) + tr(" s", " с");
    const meter = n => n > 0 ? (20 * Math.log10(n)).toFixed(1) + " dB" : "−∞ dB";
    const sec = 1000000000;

    let pending;
    const stored = async card => {
        const response = await fetch(card.querySelector("[data-original]").href, {signal: AbortSignal.timeout(45000)});
        if (!response.ok) throw Error("Last Signal · HTTP " + response.status);
        const bytes = new Uint8Array(await response.arrayBuffer());
        const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
        if (bytes.length !== Number(card.dataset.bytes) || Array.from(hash, b => b.toString(16).padStart(2,"0")).join("") !== card.dataset.sha)
            throw Error(tr("Incompatible project. Refresh this page.", "Несовместимый проект. Обновите страницу."));
        return bytes;
    };

    async function load(card) {
        const [api, source] = await Promise.all([
            aegoRuntime("try","story.wasm","aegoStoryReady","aegoStory"),
            stored(card)
        ]);
        const reply = api("","load",source);
        if (reply.error) throw Error(reply.error);
        const portrait = await createImageBitmap(new Blob([reply.download], {type:"image/png"}));
        return {api, portrait};
    }

    function save(bytes, name, type) {
        const url = URL.createObjectURL(new Blob([bytes],{type}));
        const a = document.createElement("a");
        a.href = url;
        a.download = name;
        a.click();
        setTimeout(() => URL.revokeObjectURL(url), 15000);
    }

    function mount(card) {
        const lesson = card.dataset.lesson;
        const audio = ["mix","music"].includes(lesson);
        const voice = ["line","video","record"].includes(lesson);
        const q = s => card.querySelector(s);
        const button = id => q('[data-op="'+id+'"]');
        const title = (key,text) => {button(key).querySelector("span").textContent=text};
        const canvas = q("canvas"), ctx = canvas.getContext("2d");
        const fields = q(".story-fields"), status = q(".story-status"), inside = q(".story-inside");
        const initial = {Lesson:lesson, Language:ru?"ru":"en", Speed:34, Emotion:"concern", Take:"radio",
            Section:"watch", Bar:true, Subtitles:true, HUD:true, MS:lesson==="sequence"?1300:lesson==="video"?900:lesson==="line"?650:0,
            Marker:6000, End:2000, Listener:3, Send:60};
        let opts = {...initial}, api, portrait, context, current, position, voiceKey, voiceBuffer, running=false;
        let frame=0, timer=0, epoch=0, next=0, sound=false;
        let cancelUnlock;
        const sources = new Set();
        const controls = {};
        const command = op => {
            const reply=api(lesson,op,JSON.stringify(opts));
            if (reply.error) throw Error(reply.error);
            return Object.assign(JSON.parse(reply.state),reply);
        };
        const busy = phase => {
            card.dataset.phase=phase;
            const ready=phase==="ready";
            q(".story-cost").hidden=ready||phase==="recording";
            for (const op of ["scene","archive","capture","png","play","sound"]) {
                if (button(op)) button(op).disabled=!ready;
            }
            for (const c of fields.querySelectorAll("input,select,button")) c.disabled=!ready||c.dataset.locked==="yes";
            button("start").hidden=ready||phase==="recording";
            button("start").disabled=phase==="loading";
        };
        function stop() {
            ++epoch;
            cancelUnlock?.();
            cancelUnlock=null;
            running=false;
            cancelAnimationFrame(frame);
            clearTimeout(timer);
            for (const node of sources) {
                node.onended=null;
                node.stop();
                node.disconnect();
            }
            sources.clear();
            next=0;
            if(button("play")) title("play",playText);
        }
        function silence(){
            if(context) context.close().catch(()=>{});
            context=null;
            sound=false;
            if(button("sound")) title("sound",unlock);
        }
        function fail(e){
            stop();
            silence();
            busy("failed");
            title("start",tr("Try again","Повторить"));
            status.textContent=tr("Could not run this lesson. ","Урок не запустился. ")+e.message;
        }
        function guard(fn) {
            return (...args) => {
                try{fn(...args)}catch(e){fail(e)}
            };
        }
        function field(id,label,input,unit) {
            const row=document.createElement("label");
            const text=document.createElement("span");
            text.textContent=label;
            const out=document.createElement("output");
            input.dataset.control=id;
            input.setAttribute("aria-label",label);
            const update=()=>{
                if(input.type==="checkbox")input.checked=Boolean(opts[id]);
                else input.value=opts[id];
                if(unit)out.textContent=unit(opts[id]);
            };
            controls[id]={input,update};
            update();
            input.addEventListener("input",guard(()=>{
                opts[id]=input.type==="checkbox"?input.checked:input.type==="range"?Number(input.value):input.value;
                update();
                if(id==="Mute"&&sound&&opts.Mute){silence();status.textContent=tr("Sound off","Звук выключен")}
                if(lesson==="dialogue"&&id!=="Language")opts.Answer="";
                if(lesson==="sequence"&&id!=="Language")opts.Skip=false;
                if(audio){
                    if(id==="Bar"||id==="Language"){
                        stop();
                        command("reset");
                        opts.Section="watch";
                        controls.Section?.update();
                    }
                    if(!running)draw();
                }else{
                    stop();
                    draw();
                }
            }));
            if(unit){text.append(out);row.className="story-range"}
            row.append(text,input);
            fields.append(row);
        }
        function range(id,label,min,max,step,unit) {
            const input=document.createElement("input");
            Object.assign(input,{type:"range",min,max,step});
            field(id,label,input,unit);
        }
        function toggle(id,label) {
            const el=document.createElement("input");
            el.type="checkbox";
            field(id,label,el);
        }
        function choose(id,label,list) {
            const el=document.createElement("select");
            for(const [value,text] of list)el.add(new Option(text,value));
            field(id,label,el);
        }
        function options(){
            if(lesson!=="music")choose("Language",tr("Language","Язык"),[["en","English"],["ru","Русский"]]);
            if(lesson==="dialogue"){
                toggle("Powered",tr("Both relays online","Оба реле включены"));
                toggle("Asked",tr("Already asked about the storm","О буре уже спросили"));
                const choices=document.createElement("div");
                choices.className="story-choices";
                fields.append(choices);
            }
            if(lesson==="line"){
                range("Speed",tr("Graphemes/s","Графем/с"),5,90,1,String);
                choose("Emotion",tr("Expression","Эмоция"),[["concern",tr("Concern","Тревога")],["relief",tr("Relief","Облегчение")],["neutral",tr("Neutral","Спокойствие")]]);
                choose("Take",tr("Take","Дубль"),[["radio",tr("Radio","Рация")],["studio",tr("Studio","Студия")]]);
            }
            if(lesson==="mix"){
                range("Listener",tr("Listener","Слушатель"),-8,8,1,v=>v+tr(" m"," м"));
                range("Send",tr("Tunnel send","Посыл в тоннель"),0,100,1,v=>v+"%");
                toggle("Snapshot",tr("Pause snapshot","Снимок для паузы"));
            }
            if(lesson==="music"){
                toggle("Stem",tr("Beacon layer","Слой маяка"));
                toggle("Bar",tr("Next bar","Следующий такт"));
                choose("Section",tr("Section","Секция"),[["watch",tr("Watch","Дежурство")],["alarm",tr("Alarm","Тревога")],["calm",tr("Dawn","Рассвет")]]);
            }
            if(lesson==="sequence"){
                range("End",tr("Lever clip end","Конец клипа рычага"),800,2400,10,clock);
                range("Marker",tr("Reward marker","Маркер награды"),3000,6800,10,clock);
                for(const [direction,label] of [[-1,tr("Skip before","Пропустить до")],[1,tr("Skip after","Пропустить после")]]){
                    const skip=document.createElement("button");
                    skip.type="button";
                    skip.dataset.skip=direction;
                    skip.textContent=label;
                    skip.onclick=guard(()=>{opts.MS=opts.Marker+direction;opts.Skip=true;controls.MS.update();draw()});
                    fields.append(skip);
                }
            }
            if(lesson==="video")toggle("Subtitles",tr("Captions","Субтитры"));
            if(lesson==="record")toggle("HUD",tr("Status bar","Индикатор"));
            if(voice)toggle("Mute",tr("Mute","Без звука"));
            if(voice||lesson==="sequence")
                range("MS",tr("Playhead","Позиция"),0,lesson==="line"?5000:lesson==="sequence"?8000:3000,1,clock);
        }

        const box=(x,y,w,h,color)=>{ctx.fillStyle=color;ctx.fillRect(x,y,w,h)};
        const type=(label,x,y,size=25,color="#f0f5f2")=>{
            ctx.fillStyle=color;
            ctx.font="500 "+size+"px 'IBM Plex Sans',sans-serif";
            ctx.fillText(label,x,y);
        };
        function visual(r){
            const mint="#71efcf",amber="#ffb462",soft="#90b6c6";
            if(r.pixels){
                canvas.width=r.Width;canvas.height=r.Height;
                ctx.putImageData(new ImageData(new Uint8ClampedArray(r.pixels.buffer),r.Width,r.Height),0,0);
                return;
            }
            canvas.width=640;canvas.height=360;
            box(0,0,640,360,"#0c202c");
            for(let x=0;x<640;x+=40)box(x,0,1,360,"#193744");
            for(let y=0;y<360;y+=40)box(0,y,640,1,"#193744");
            if(lesson==="line"||lesson==="dialogue"){
                const [x,y]=({concern:[629,2],relief:[2,629],neutral:[2,2]})[r.Sprite]||[2,2];
                ctx.drawImage(portrait,x,y,623,623,140,0,360,360);
                box(15,16,124,44,"#0a1725");
                type(tr("MIRA","МИРА"),31,47,26,mint);
                if(lesson==="dialogue")for(let i=0;i<2;i++){
                    box(485,244+48*i,138,40,"#0a1725");
                    box(496,257+48*i,14,14,opts.Powered?mint:amber);
                    type((i?"B":"A")+"  "+(opts.Powered?"ON":"OFF"),520,273+48*i,22);
                }
            }else if(lesson==="sequence"){
                type(r.Shot,36,49,24,mint);
                box(144,99,90,149,"#234757");
                ctx.save();
                ctx.translate(189,167);
                ctx.rotate(-r.Angle*Math.PI/180);
                box(-9,-7,18,102,mint);box(-30,85,60,33,amber);ctx.restore();
                box(376,75,180,206,"#0a1725");
                if(opts.MS<2000)box(389,86,154,195,"#376879");
                else {box(389,86,154,12,mint);type(tr("OPEN","ОТКРЫТО"),408,192,26,mint)}
                box(32,312,576,7,"#375467");box(68,312,(opts.End-500)*.072,7,mint);
                box(32+opts.Marker*.072,294,4,42,amber);
                box(32+opts.MS*.072,302,3,26,"#fff");
            }else if(audio){
                type(lesson==="mix"?tr("TRANSMITTER","ПЕРЕДАТЧИК"):r.Section.toUpperCase(),32,51,29,mint);
                if(lesson==="mix"){
                    box(320,80,280,71,"#225366");
                    type(tr("Tunnel","Тоннель"),412,125);
                    box(317,68,6,92,amber);
                    const x=320+opts.Listener*35;
                    ctx.beginPath();ctx.arc(x,115,15,0,Math.PI*2);
                    ctx.fillStyle=mint;ctx.fill();
                    type(tr("Listener","Слушатель"),Math.min(472,Math.max(30,x-51)),192,23,mint);
                }else{
                    const phase=(r.Frame%96000)/96000;
                    for(let i=0;i<16;i++)box(32+36*i,88,29,i%4===0?70:48,i<=phase*16?mint:"#264456");
                    type(r.Route?"→ "+r.Route:tr("120 BPM · 4/4","120 уд/мин · 4/4"),32,198,27,amber);
                }
                for(const [i,name,n] of [[0,"RMS",r.RMS],[1,lesson==="mix"?"FX":"Peak",lesson==="mix"?r.Wet:r.Peak]]){
                    const y=229+i*56;
                    type(name,32,y+20,22,soft);
                    box(104,y,493,24,"#193d4d");
                    box(104,y,493*Math.max(0,Math.min(1,1+Math.log10(n)/3)),24,i?amber:mint);
                }
            }
        }
        function show(r){
            current=r;
            visual(r);
            const line=q(".story-line");
            line.replaceChildren(r.Text);
            if(r.Highlight){
                const word=document.createElement("mark");
                word.textContent=r.Highlight;
                line.append(word);
            }
            if(r.Rest){
                const rest=document.createElement("span");
                rest.textContent=r.Rest;
                line.append(rest);
            }
            if(lesson==="dialogue"){
                const choices=q(".story-choices");
                choices.replaceChildren();
                for(const v of r.Choices){
                    const item=document.createElement("button");
                    item.type="button";
                    item.disabled=!v.Enabled;
                    item.dataset.answer=v.ID;
                    item.dataset.locked=v.Enabled?"no":"yes";
                    item.textContent=v.Text;
                    item.setAttribute("aria-pressed",String(opts.Answer===v.ID));
                    item.onclick=guard(()=>{
                        opts.Answer=v.ID;
                        draw();
                        q('[data-answer="'+v.ID+'"]')?.focus();
                    });
                    choices.append(item);
                    if(!v.Enabled&&v.Reason){
                        const reason=document.createElement("small");
                        reason.textContent=v.Reason;
                        choices.append(reason);
                    }
                }
            }
            let values;
            if(lesson==="mix")values=[r.Zone||tr("Outside","Снаружи"),tr("Gain ","Усиление ")+meter(r.Gain),"RMS "+meter(r.RMS),"FX "+meter(r.Wet)];
            if(lesson==="music"){
                values=[r.Section+(r.Route?" → "+r.Route:""),tr("Sample ","Отсчёт ")+r.Frame,r.Transition?tr("Boundary ","Граница ")+r.Transition:"","RMS "+meter(r.RMS)];
                controls.Stem.input.disabled=Boolean(r.Route)||r.Section!=="watch";
                controls.Section.input.disabled=Boolean(r.Route)||r.Section!=="watch";
            }
            if(lesson==="dialogue")values=[r.Locale,r.Route];
            if(lesson==="line")values=[r.Locale,r.Take,r.Cue,r.Sprite];
            if(lesson==="sequence")values=[r.Route,r.Shot,Math.round(r.Angle)+"°",tr("Rewards ","Награды ")+r.Before+" → "+r.Rewards,tr("Coins ","Монеты ")+r.Coins];
            if(lesson==="video"||lesson==="record")values=[r.Locale,r.Backend,"PTS "+(r.PTS/sec).toFixed(3)+" s",r.Cue];
            q(".story-values").textContent=values.filter(Boolean).join("  ·  ");
        }
        function draw(){show(command("draw"))}

        function schedule(buffer,delay=0,offset=0){
            const src=context.createBufferSource();
            const gain=context.createGain();
            gain.gain.value=.55;
            src.buffer=buffer;src.connect(gain).connect(context.destination);
            sources.add(src);
            src.onended=()=>{sources.delete(src);src.disconnect();gain.disconnect()};
            src.start(delay,offset);
        }
        function pump(){
            if(!running)return;
            if(sound&&context.state!=="running"){stop();silence();status.textContent=tr("Audio suspended","Звук приостановлен");return}
            if(sound){
                while(next<context.currentTime+.12){
                    const r=command("draw");
                    const samples=new Float32Array(r.sound.buffer);
                    const pcm=context.createBuffer(2,samples.length/2,48000);
                    for(let ch=0;ch<2;ch++){
                        const dest=pcm.getChannelData(ch);
                        for(let i=0;i<dest.length;i++)dest[i]=samples[i*2+ch];
                    }
                    next=Math.max(next,context.currentTime+.012);
                    schedule(pcm,next);
                    next+=pcm.duration;
                    show(r);
                }
            }else draw();
            timer=setTimeout(guard(pump),sound?24:85);
        }
        function advance(){
            if(!running)return;
            opts.MS=Math.min(current.Duration,Math.floor(performance.now()-position));
            controls.MS.update();
            draw();
            if(opts.MS>=current.Duration){stop();return}
            frame=requestAnimationFrame(guard(advance));
        }
        async function play(){
            stop();
            const request=epoch;
            try{
                if(audio){
                    running=true;
                    title("play",tr("Pause","Пауза"));
                    pump();
                    return;
                }
                if(opts.MS>=current.Duration){opts.MS=0;controls.MS.update();draw()}
                if(sound&&!opts.Mute){
                    const key=opts.Language+"-"+opts.Take;
                    if(voiceKey!==key){
                        const bytes=command("voice").sound;
                        const decoded=await context.decodeAudioData(bytes.buffer);
                        if(request!==epoch)return;
                        voiceKey=key;voiceBuffer=decoded;
                    }
                    if(opts.MS/1000<voiceBuffer.duration)schedule(voiceBuffer,0,opts.MS/1000);
                }
                position=performance.now()-opts.MS;
                running=true;
                title("play",tr("Pause","Пауза"));
                advance();
            }catch(e){if(request===epoch)fail(e)}
        }
        async function enable(){
            if(sound){stop();silence();status.textContent=tr("Sound off","Звук выключен");return}
            stop();
            const request=epoch;
            try{
                const device=new AudioContext();
                context=device;
                let timeout;
                const deadline=new Promise((_,reject)=>{
                    timeout=setTimeout(()=>reject(Error("audio timeout")),3000);
                    cancelUnlock=()=>{
                        silence();
                        reject(Error("cancelled"));
                    };
                });
                try{
                    await Promise.race([device.resume(),deadline]);
                }finally{
                    clearTimeout(timeout);
                    if(request===epoch)cancelUnlock=null;
                }
                if(request!==epoch)return;
                if(context.state!=="running")throw Error(context.state);
                sound=true;
                title("sound",tr("Disable sound","Выключить звук"));
                status.textContent=tr("Sound enabled for this lesson","Звук включён для этого урока");
                if(voice){opts.Mute=false;controls.Mute.update();opts.MS=0;controls.MS.update()}
                play();
            }catch(e){
                if(request!==epoch)return;
                silence();
                status.textContent=tr("Audio blocked. Enable sound to retry.","Звук заблокирован. Нажмите «Включить звук» ещё раз.");
            }
        }
        function capture(){
            stop();busy("recording");
            const request=epoch;
            let start=true;
            const tick=guard(()=>{
                if(epoch!==request)return;
                const r=command(start?"capture":"step");
                start=false;
                show(r);
                status.textContent=tr("Recording ","Запись ")+clock(r.PTS/1e6);
                if(!r.download){frame=requestAnimationFrame(tick);return}
                save(r.download,"last-signal.mkv","video/x-matroska");
                busy("ready");
                draw();
                status.textContent=tr("Saved 3 s · 72 frames","Сохранено 3 с · 72 кадра");
            });
            tick();
        }
        function reset(){
            stop();silence();
            command("reset");
            opts={...initial};
            for(const c of Object.values(controls))c.update();
            busy("ready");draw();
            status.textContent=resetText;
        }
        button("start").onclick=async()=>{
            stop();
            const request=epoch;
            busy("loading");
            status.textContent=tr("Loading the game and its sources…","Загружаем игру и исходники…");
            try{
                if(!pending)pending=load(card).catch(e=>{pending=null;throw e});
                const app=await pending;
                if(request!==epoch)return;
                ({api,portrait}=app);
                if(!fields.children.length)options();
                inside.hidden=false;
                reset();
            }catch(e){if(request===epoch)fail(e)}
        };
        button("reset").onclick=guard(reset);
        if(audio||voice){
            button("sound").onclick=enable;
            button("play").onclick=guard(()=>running?stop():play());
        }
        if(lesson==="record"){
            button("png").onclick=guard(()=>save(command("png").download,"last-signal.png","image/png"));
            button("capture").onclick=guard(capture);
        }
        for(const op of ["scene","archive"]){
            button(op).onclick=guard(()=>{
                const scene=op==="scene";
                save(command(op).download,scene?"main.aescene":"last-signal-current.zip",scene?"text/plain":"application/zip");
            });
        }
        document.addEventListener("visibilitychange",()=>{
            if(document.hidden&&(running||context)){stop();silence();status.textContent=tr("Playback paused","Пауза")}
        });
        document.addEventListener("aego-runtime-exit",e=>{
            if(e.detail.runtime!==api)return;
            pending=null;
            fail(Error(e.detail.message));
        });
        window.addEventListener("pagehide",()=>{
            stop();silence();
            if(api&&card.dataset.phase!=="failed")reset();
            else if(card.dataset.phase==="loading")busy("idle");
        });
        busy("idle");
    }
    cards.forEach(mount);
})();
