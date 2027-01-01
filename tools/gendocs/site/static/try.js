"use strict";

(function () {
    const blocks = [...document.querySelectorAll(".try[data-scene]")];
    if (!blocks.length) return;
    globalThis.aegoSoundDefault = true;
    const ru = document.documentElement.lang === "ru";
    const t = (en, rus) => (ru ? rus : en);
    const starters = new Map();
    const texts = new Map();
    const originals = new WeakMap();
    let checkedBuild;
    let api = null;
    let active = null;
    let canvas = null;
    let clearInputHint = null;
    let touch = null;
    let requestGen = 0;

    async function boot(report) {
        const build = document.querySelector?.('meta[name="aego-docs-build"]')?.content;
        if (build && checkedBuild !== build) {
            const root = document.querySelector('meta[name="aego-root"]')?.content || "";
            const controller = new AbortController();
            const timeout = setTimeout(() => controller.abort(), 30000);
            let manifest;
            try {
                const response = await fetch(root + "docs-build.json", {cache: "no-cache", signal: controller.signal});
                if (response.ok) manifest = await response.json();
            } finally {
                clearTimeout(timeout);
            }
            if (manifest?.buildID !== build) {
                throw new Error(t("The documentation has changed. Reload this page to start the example.",
                    "Документация обновилась. Перезагрузите страницу, чтобы запустить пример."));
            }
            checkedBuild = build;
        }
        return globalThis.aegoRuntime("try", "aego-docs.wasm", "aegoDocsReady", "aegoDocs", report);
    }

    function call(method, payload) {
        return JSON.parse(api.call(method, JSON.stringify(payload || {})));
    }

    function syncTheme() {
        if (api) call("theme", { theme: globalThis.aegoTheme || "dark" });
        if (api) call("lang", { lang: document.documentElement.lang || "en" });
    }
    document.addEventListener("aego-theme", syncTheme);

    function status(b, text, error) {
        const s = b.querySelector(".try-status");
        const limited = !error && b.querySelector('canvas[data-aego-renderer="canvas2d"]');
        s.textContent = limited ? t("Canvas 2D · Simplified view. Meshes, 3D and shader effects require WebGL 2. ",
            "Canvas 2D · Упрощённый режим. Для мешей, 3D и шейдерных эффектов нужен WebGL 2. ") + text : text;
        s.classList.toggle("error", !!error);
    }

    function setValue(cell, value) {
        if (cell.dataset.kind === "color") {
            cell.textContent = "";
            const sw = document.createElement("i");
            sw.className = "sw";
            sw.style.background = value;
            cell.append(sw, value);
        } else {
            cell.textContent = value;
        }
    }

    function show(b, text, values) {
        texts.set(b, text);
        if (!values) return;
        for (const cell of b.querySelectorAll(".st-fields .v[data-k]")) {
            if (!(cell.dataset.k in values)) continue;
            if (cell.dataset.orig === undefined) cell.dataset.orig = cell.textContent;
            const v = values[cell.dataset.k];
            if (cell.textContent !== v) setValue(cell, v);
            cell.classList.toggle("changed", v !== cell.dataset.orig);
        }
    }

    globalThis.aegoDocsChanged = (text, values) => {
        if (active) show(active, text, values ? JSON.parse(values) : null);
    };

    globalThis.aegoDocsPlaybackChanged = (playing, paused) => {
        if (!active || !["running", "paused", "ready"].includes(active.dataset.state)) return;
        active.dataset.state = paused ? "paused" : playing ? "running" : "ready";
    };

    function progress(b) {
        const box = document.createElement("div");
        box.className = "try-progress";
        box.innerHTML = '<div class="label">Loading the engine</div><div class="bar"><i></i></div><div class="phase"></div>';
        const bar = box.querySelector(".bar i");
        const phase = box.querySelector(".phase");
        const label = box.querySelector(".label");
        const update = (s) => {
            if (active !== b) return;
            const pct = s.total ? Math.min(100, (s.got * 100) / s.total) : 0;
            if (s.phase === "download") {
                bar.style.width = pct + "%";
                const wire = s.wire || s.total;
                phase.textContent = s.total ? `${globalThis.aegoMB((s.got * wire) / s.total)} of ${globalThis.aegoMB(wire)}` : globalThis.aegoMB(s.got);
            } else if (s.phase === "cache") {
                label.textContent = t("Starting the engine", "Запуск движка");
                phase.textContent = t("From the browser cache", "Из кэша браузера");
            } else if (s.phase === "compile") {
                bar.style.width = "100%";
                label.textContent = t("Compiling", "Компиляция");
                phase.textContent = "";
            } else if (s.phase === "start") {
                label.textContent = t("Starting the scene", "Запуск сцены");
            }
        };
        return { box, update };
    }

    let soundTimer = 0;
    let eventTimer = 0;

    function refreshEvents(b) {
        const panel = b.querySelector(".try-events");
        if (!api || b !== active || !panel?.open || document.hidden) return;
        const records = call("events").events || [];
        const text = records.map(e => `#${e.count} · ${t("tick", "тик")} ${e.tick} · ${e.name}(${(e.args || []).join(", ")}) · ${e.source}`).join("\n")
            || t("Waiting for the selected node to emit a signal.", "Ожидание сигнала от выбранного узла.");
        const log = panel.querySelector("pre");
        if (log.textContent !== text) log.textContent = text;
    }

    function trackEvents(b) {
        clearInterval(eventTimer);
        const panel = b.querySelector(".try-events");
        if (b !== active || !panel?.open || panel.hidden) return;
        refreshEvents(b);
        eventTimer = setInterval(() => refreshEvents(b), 400);
    }

    function audio() {
        if (typeof globalThis.aegoAudioStats !== "function") return null;
        try {
            return JSON.parse(globalThis.aegoAudioStats());
        } catch (_) {
            return null;
        }
    }

    function syncSound(b) {
        const btn = b.querySelector(".try-sound");
        const st = audio();
        if (!btn || !st || active !== b) return;
        const meter = b.querySelector(".try-audio-level");
        if (meter && Number.isFinite(st.rms)) {
            meter.hidden = false;
            meter.value = st.rms;
            const label = t("Output RMS", "Уровень выхода RMS");
            meter.setAttribute("aria-label", label);
            meter.title = label + " " + st.rms.toFixed(3);
        }
        const state = st.muted ? "muted" : st.running ? "on" : "blocked";
        if (btn.dataset.state === state && !btn.hidden) return;
        btn.hidden = false;
        btn.dataset.state = state;
        btn.setAttribute("aria-pressed", String(state === "on"));
        btn.querySelector("span").textContent = state === "on" ? t("Sound on", "Звук включён") : state === "muted" ? t("Sound off", "Звук выключен") : t("Turn sound on", "Включить звук");
        btn.title = state === "on" ? t("Mute the scene", "Выключить звук сцены") : state === "muted" ? t("Unmute the scene", "Включить звук сцены") : t("The browser holds sound until you click the page", "Браузер не даёт звук, пока вы не нажмёте на страницу");
    }

    function watchSound(b) {
        clearInterval(soundTimer);
        if (!b.querySelector(".try-sound")) return;
        syncSound(b);
        soundTimer = setInterval(() => syncSound(b), 400);
    }

    function setupExperiments(b, panel) {
        const select = panel.querySelector("select");
        const options = [...select.options];
        const picker = document.createElement("div");
        picker.className = "try-picker";
        const title = document.createElement("span");
        title.setAttribute("aria-hidden", "true");
        select.replaceWith(picker);
        picker.append(select, title);
        const showTitle = () => title.textContent = select.selectedOptions[0]?.textContent || "";
        showTitle();
        select.addEventListener("change", showTitle);
        const filters = panel.querySelectorAll("[data-filter]");
        for (const button of filters) {
            const kind = button.dataset.filter;
            const choices = options.filter(o => kind === "all" || o.dataset.kind === kind ||
                (kind === "featured" && o.dataset.featured === "true"));
            if (!choices.length || (kind !== "all" && choices.length === options.length)) {
                button.hidden = true;
                continue;
            }
            button.textContent += " · " + choices.length;
            button.addEventListener("click", () => {
                if (button.getAttribute("aria-pressed") === "true") return;
                stopExperiment(b, false);
                for (const tab of filters) tab.setAttribute("aria-pressed", String(button === tab));
                select.replaceChildren(...choices);
                select.selectedIndex = 0;
                showTitle();
                for (const step of panel.querySelectorAll("[data-step]")) step.hidden = choices.length < 2;
            });
        }
        for (const step of panel.querySelectorAll("[data-step]")) {
            step.hidden = options.length < 2;
            step.addEventListener("click", () => {
                select.selectedIndex = (select.selectedIndex + Number(step.dataset.step) + select.length) % select.length;
                showTitle();
                stopExperiment(b, false);
            });
        }
        panel.querySelector(".try-run").addEventListener("click", () => runExperiment(b, panel));
        select.addEventListener("change", () => stopExperiment(b, true));
    }

    function experimentBusy(panel, busy) {
        for (const control of panel.querySelectorAll("select, [data-step], [data-filter]")) control.disabled = busy;
        panel.querySelector(".try-run").textContent = busy ? t("Cancel", "Отменить") : t("Run from start", "Запустить с начала");
    }

    function reading(value) {
        if (typeof value === "boolean") return value ? t("Yes", "Да") : t("No", "Нет");
        if (typeof value === "string") return value || t("(empty)", "(пусто)");
        return JSON.stringify(value, (_, v) =>
            typeof v === "number" && !Number.isInteger(v) ? Number(v.toPrecision(7)) : v) ?? "—";
    }

    function showComparison(output, component, keys, before, after) {
        const title = document.createElement("strong");
        title.textContent = t("Before → After", "До → После");
        output.replaceChildren(title);
        for (const key of keys) {
            const label = key.startsWith(component + ".") ? key.slice(component.length + 1) : key;
            const row = document.createElement("span");
            row.className = "try-reading";
            const name = document.createElement("span");
            name.textContent = ({
                LiveParticles: t("Live sparks", "Живые искры"),
                "Particles.Emitting": t("Emitting", "Выпуск частиц"),
                "Particles.Playing": t("Playing", "Воспроизведение")
            })[label] || label;
            name.title = key;
            const old = document.createElement("span");
            const current = document.createElement("span");
            old.textContent = reading(before[key]);
            current.textContent = reading(after[key]);
            old.title = JSON.stringify(before[key]) ?? "—";
            current.title = JSON.stringify(after[key]) ?? "—";
            if (old.title !== current.title && old.textContent === current.textContent) {
                old.textContent = old.title;
                current.textContent = current.title;
            }
            if (old.textContent !== current.textContent) current.className = "changed";
            row.append(name, " ", old, " → ", current);
            output.append(row);
        }
    }

    let experiment = null;

    function stopExperiment(b, reset) {
        const panel = b.querySelector(".try-experiment");
        if (!panel) return;
        const output = panel.querySelector("output");
        output.textContent = "";
        output.classList.remove("error");
        if (experiment?.block !== b) return;
        cancelAnimationFrame(experiment.frame);
        experiment = null;
        experimentBusy(panel, false);
        b.querySelector(".try-stage").inert = false;
        for (const key of b.querySelectorAll(".try-touch button")) key.disabled = false;
        for (const button of b.querySelectorAll("[data-tile-tool]")) button.disabled = false;
        if (reset && b === active && api) {
            const reply = call("reset");
            call("control", {enabled: false});
            if (reply.error) status(b, reply.error, true);
            else show(b, reply.text, reply.values);
        }
    }

    async function runExperiment(b, panel) {
        if (active !== b || !api) return;
        if (experiment) {
            stopExperiment(b, true);
            return;
        }
        const select = panel.querySelector("select");
        const output = panel.querySelector("output");
        const trial = JSON.parse(select.value);
        const warmup = Number(panel.dataset.warmup);
        const component = b.dataset.select;
        touch?.cancel();
        const job = {block: b, frame: 0};
        experiment = job;
        experimentBusy(panel, true);
        output.classList.remove("error");
        output.textContent = t("Running…", "Выполняется…");
        b.querySelector(".try-stage").inert = true;
        for (const key of b.querySelectorAll(".try-touch button")) key.disabled = true;
        for (const button of b.querySelectorAll("[data-tile-tool]")) button.disabled = true;

        function command(method, params) {
            if (job !== experiment) throw new Error("cancelled");
            const reply = method === "set" ? JSON.parse(api.call(method, params)) : call(method, params);
            if (reply.error) throw new Error(reply.error);
            if (reply.text) show(b, reply.text, reply.values);
            return reply;
        }
        async function advance(frames, keys) {
            command("advance", {frames, keys});
            const deadline = performance.now() + 120000;
            do {
                await new Promise(resolve => { job.frame = requestAnimationFrame(resolve); });
                if (performance.now() > deadline) throw new Error(t("Frame timeout", "Истекло время ожидания кадра"));
            } while (command("state").control.remaining > 0);
        }
        async function settle() {
            if (component !== "save.Persist") return;
            let saved = false, loaded = false;
            for (let i = 0; i < 150; i++) {
                for (const line of command("log").log || []) {
                    if (line.error) throw new Error(line.text);
                    saved ||= line.text === "game saved";
                    loaded ||= line.text === "game loaded";
                }
                await advance(4);
                if (saved && loaded) return;
            }
            throw new Error(t("Save or load did not complete", "Сохранение или загрузка не завершились"));
        }
        function observe() {
            const result = command("inspect", {component, fields: trial.fields}).inspection;
            if (!result?.runtimeExecuting) throw new Error(t("Scene is stopped", "Сцена остановлена"));
            return result.observables;
        }
        try {
            command("control", {enabled: true, framesPerDraw: 1});
            if (component === "save.Persist") command("log");
            command("reset");
            await advance(warmup);
            await settle();
            for (const edit of trial.setup || []) {
                command("set", edit);
                await advance(warmup);
            }
            const before = observe();
            if (trial.tool) command("tileAuthor", {operation: trial.tool});
            if (trial.toggle) command("scriptEnabled", trial.toggle);
            if (trial.edit) command("set", trial.edit);
            for (const step of trial.inputs) await advance(step.frames, step.keys);
            await settle();
            const after = observe();
            command("control", {enabled: false});
            stopExperiment(b, false);
            showComparison(output, component, trial.fields, before, after);
        } catch (error) {
            if (experiment !== job) return;
            stopExperiment(b, true);
            output.classList.add("error");
            output.textContent = error.message;
        }
    }

    function release(b) {
        if (active === b && api && ["running", "paused", "ready"].includes(b.dataset.state)) {
            const current = call("text");
            if (current.text) texts.set(b, current.text);
        }
        touch?.dispose();
        touch = null;
        stopExperiment(b, false);
        const panel = b.querySelector(".try-experiment");
        if (panel) panel.hidden = true;
        b.dataset.state = "idle";
        if (active === b && api) call("unload");
        clearInterval(eventTimer);
        const events = b.querySelector(".try-events");
        if (events) {
            events.open = false;
            events.hidden = true;
            events.querySelector("pre").textContent = "";
        }
        clearInterval(soundTimer);
        if (clearInputHint) clearInputHint();
        const sound = b.querySelector(".try-sound");
        if (sound) sound.hidden = true;
        const meter = b.querySelector(".try-audio-level");
        if (meter) meter.hidden = true;
        b.classList.remove("active");
        const stage = b.querySelector(".try-stage");
        stage.textContent = "";
        for (const el of starters.get(b)) stage.appendChild(el);
        b.querySelector(".try-reset").disabled = true;
        for (const button of b.querySelectorAll("[data-tile-tool]")) button.disabled = true;
        const currentProject = b.querySelector(".try-edited-project");
        if (currentProject) currentProject.disabled = true;
        status(b, "");
    }

    window.addEventListener("pagehide", () => {
        ++requestGen;
        if (active) {
            release(active);
            active.dataset.state = "disposed";
        }
        active = null;
    });

    document.addEventListener("aego-runtime-exit", ({detail}) => {
        if (!api || api !== detail.runtime) return;
        ++requestGen;
        api = null;
        if (active) {
            const block = active;
            release(block);
            active = null;
            block.dataset.state = "failed";
            status(block, t("The runtime stopped. Start the example again. ", "Среда выполнения остановилась. Запустите пример ещё раз. ") + detail.message, true);
        }
        canvas = null;
    });

    // Defer the press until we can tell a tap or a horizontal edit from vertical scrolling.
    function touchControls(b, stage) {
        const view = canvas;
        const listeners = new AbortController();
        const {signal} = listeners;
        const keys = document.createElement("div");
        keys.className = "try-touch";
        keys.setAttribute("role", "group");
        keys.setAttribute("aria-label", t("Scene controls", "Управление сценой"));
        const hint = document.createElement("span");
        hint.textContent = t("Swipe the scene to scroll the page. Swipe the Inspector to see more fields.",
            "Смахните по сцене для прокрутки страницы, по Инспектору — для просмотра полей.");
        const thumb = document.createElement("span");
        thumb.className = "try-scroll";
        stage.appendChild(thumb);
        stage.after(keys);
        let gesture = null, replaying = false, fade;
        function forward(type, e) {
            replaying = true;
            try {
                view.dispatchEvent(new PointerEvent(type, e));
            } finally {
                replaying = false;
            }
        }
        function cancel() {
            if (gesture?.mode === "drag") forward("pointercancel", gesture.start);
            gesture = null;
        }
        function position(e) {
            const v = call("viewport").viewport;
            const rect = view.getBoundingClientRect();
            if (!v || !rect.width || !rect.height) return;
            const scale = v.canvasHeight / rect.height;
            const x = (e.clientX - rect.left) * v.canvasWidth / rect.width;
            const y = (e.clientY - rect.top) * scale;
            return {v, scale, inspector: x >= v.inspectorX && y >= v.inspectorY};
        }
        function showScroll(v) {
            const h = v.canvasHeight - v.inspectorY;
            const length = Math.max(24, h*h / (h + v.scrollLimit));
            const top = v.inspectorY + (h-length) * v.scroll / v.scrollLimit;
            thumb.style.top = top / v.canvasHeight * 100 + "%";
            thumb.style.height = length / v.canvasHeight * 100 + "%";
            thumb.style.opacity = "1";
            clearTimeout(fade);
            fade = setTimeout(() => thumb.style.opacity = "", 600);
        }
        function press(g) {
            g.mode = "drag";
            view.focus({preventScroll: true});
            forward("pointerdown", g.start);
        }
        function pointer(e) {
            if (replaying || e.pointerType !== "touch") return;
            if (!e.isPrimary) {
                cancel();
                e.stopImmediatePropagation();
                return;
            }
            if (e.type === "pointerdown") {
                const p = position(e);
                if (!p) return;
                gesture = {...p, start: e, y: e.clientY};
                view.setPointerCapture(e.pointerId);
                e.preventDefault();
                e.stopImmediatePropagation();
                return;
            }
            const g = gesture;
            if (!g || g.start.pointerId !== e.pointerId) return;
            if (e.type === "pointercancel" || e.type === "lostpointercapture") {
                gesture = null;
                return;
            }
            if (!g.mode) {
                const dx = Math.abs(e.clientX - g.start.clientX);
                const dy = Math.abs(e.clientY - g.start.clientY);
                if (Math.max(dx, dy) < 8 && e.type !== "pointerup") {
                    e.stopImmediatePropagation();
                    return;
                }
                if (dy < 8 || dx > dy) {
                    press(g);
                } else {
                    const room = e.clientY < g.y ? g.v.scroll < g.v.scrollLimit : g.v.scroll > 0;
                    g.mode = g.v.popup ? "popup" : g.inspector && room ? "properties" : "article";
                }
            }
            if (e.type === "pointerup") gesture = null;
            if (g.mode === "drag") return;
            e.stopImmediatePropagation();
            const pixels = g.y - e.clientY;
            g.y = e.clientY;
            if (!pixels) return;
            if (g.mode === "article") {
                window.scrollBy({top: pixels, behavior: "instant"});
            } else if (g.mode === "popup") {
                view.dispatchEvent(new WheelEvent("wheel", {clientX: g.start.clientX, clientY: g.start.clientY,
                    deltaY: pixels * g.scale, cancelable: true}));
            } else {
                const {viewport} = call("scrollInspector", {delta: pixels * g.scale});
                if (!viewport) return;
                if (viewport.scrollLimit) showScroll(viewport);
                const rest = pixels - (viewport.scroll - g.v.scroll) / g.scale;
                g.v = viewport;
                if (Math.abs(rest) >= 1) {
                    g.mode = "article";
                    window.scrollBy({top: rest, behavior: "instant"});
                }
            }
        }
        for (const type of ["pointerdown", "pointermove", "pointerup", "pointercancel", "lostpointercapture"]) {
            view.addEventListener(type, pointer, {capture: true, signal});
        }
        view.addEventListener("wheel", e => {
            const p = position(e);
            if (!p || p.v.popup) return;
            const edge = e.deltaY < 0 ? p.v.scroll <= 0 : p.v.scroll >= p.v.scrollLimit;
            if (e.ctrlKey || (!p.inspector && document.activeElement !== view) ||
                (p.inspector && p.v.canvasWidth === p.v.width && edge)) e.stopImmediatePropagation();
        }, {capture: true, passive: true, signal});

        const releases = [];
        function releaseKeys() {
            cancel();
            for (const finish of releases) finish();
        }
        const labels = {
            Space: t("Space", "Пробел"), Up: "↑", Down: "↓", Left: "←", Right: "→"
        };
        const arrows = {Left: t("Left", "Влево"), Right: t("Right", "Вправо"), Up: t("Up", "Вверх"), Down: t("Down", "Вниз")};
        for (const name of (b.dataset.input || "").split(", ")) {
            if (!/^(?:[A-Z]|Left|Right|Up|Down|Space|Enter|Tab|Escape)$/.test(name)) continue;
            const button = document.createElement("button");
            button.type = "button";
            button.textContent = labels[name] || name;
            button.dataset.key = name;
            if (arrows[name]) button.setAttribute("aria-label", arrows[name]);
            const code = name.length === 1 ? "Key" + name : /^(Left|Right|Up|Down)$/.test(name) ? "Arrow" + name : name;
            function send(type) {
                const key = name === "Space" ? " " : name.length === 1 ? name.toLowerCase() : code;
                view.dispatchEvent(new KeyboardEvent(type, {key, code, cancelable: true}));
            }
            let held = false;
            function down() {
                if (experiment || held || call("focusGame").error) return;
                view.focus({preventScroll: true});
                held = true;
                button.classList.add("held");
                send("keydown");
            }
            function up() {
                if (!held) return;
                held = false;
                button.classList.remove("held");
                send("keyup");
            }
            // A quick tap sends both edges. A hold supports movement and simultaneous keys.
            let timer, owner;
            button.addEventListener("pointerdown", e => {
                if (e.button !== 0 || owner !== undefined) return;
                e.preventDefault();
                button.setPointerCapture(e.pointerId);
                owner = e.pointerId;
                timer = setTimeout(down, 110);
            });
            function finish(e) {
                if (e && e.pointerId !== owner) return;
                clearTimeout(timer);
                owner = undefined;
                if (e?.type === "pointerup") down();
                up();
            }
            for (const type of ["pointerup", "pointercancel", "lostpointercapture"]) button.addEventListener(type, finish);
            releases.push(finish);
            button.addEventListener("click", e => {
                if (!e.detail && !e.pointerType) {
                    down();
                    up();
                }
            });
            keys.appendChild(button);
        }
        keys.appendChild(hint);
        window.addEventListener("blur", releaseKeys, {signal});
        window.addEventListener("resize", releaseKeys, {signal});
        view.addEventListener("blur", releaseKeys, {signal});
        document.addEventListener("visibilitychange", releaseKeys, {signal});
        function dispose() {
            releaseKeys();
            listeners.abort();
            clearTimeout(fade);
            thumb.remove();
            keys.remove();
        }
        return {cancel: releaseKeys, dispose};
    }

    function inputHint(stage) {
        if (stage.querySelector(".try-input")) return;
        const hint = document.createElement("div");
        hint.className = "try-input";
        const keys = stage.closest(".try").dataset.input;
        hint.textContent = t("Click the game to use the keyboard", "Нажмите на сцену для управления") + (keys ? " · " + keys : "");
        stage.appendChild(hint);
        const done = () => {
            hint.remove();
            canvas.removeEventListener("pointerdown", onPointerDown);
            clearInputHint = null;
        };
        const onPointerDown = (event) => {
            if (event.button !== 0 || event.isPrimary === false) return;
            let v;
            try {
                v = call("viewport").viewport;
            } catch (_) {
                return;
            }
            const r = canvas.getBoundingClientRect();
            if (!v || ![v.x, v.y, v.width, v.height, v.canvasWidth, v.canvasHeight, r.width, r.height].every(Number.isFinite) ||
                v.width <= 0 || v.height <= 0 || v.canvasWidth <= 0 || v.canvasHeight <= 0 || r.width <= 0 || r.height <= 0) return;
            const x = (event.clientX - r.left) * v.canvasWidth / r.width;
            const y = (event.clientY - r.top) * v.canvasHeight / r.height;
            if (x >= v.x && x < v.x + v.width && y >= v.y && y < v.y + v.height) done();
        };
        clearInputHint = done;
        canvas.addEventListener("pointerdown", onPointerDown);
    }

    function unlockAudio(b) {
        if (!b.querySelector(".try-sound")) return;
        const old = globalThis.aegoAudioContext;
        if (old && old.state !== "closed") {
            old.resume().catch(() => {});
            return;
        }
        const C = window.AudioContext || window.webkitAudioContext;
        if (!C) return;
        try {
            globalThis.aegoAudioContext = new C({ latencyHint: "interactive", sampleRate: 48000 });
        } catch (_) {
            try {
                globalThis.aegoAudioContext = new C({ latencyHint: "interactive" });
            } catch (_) {
                return;
            }
        }
        globalThis.aegoAudioContext.resume().catch(() => {});
    }

    async function activate(b) {
        if (active === b) return;
        unlockAudio(b);
        if (active && active !== b) release(active);

        const currentGen = ++requestGen;
        active = b;
        b.dataset.state = "loading";
        status(b, t("Starting the example…", "Запуск примера…"));

        if (!canvas) {
            canvas = document.createElement("canvas");
            canvas.setAttribute("data-aego", "");
            canvas.tabIndex = 0;
            canvas.setAttribute("aria-label", t("Interactive scene with the Inspector", "Интерактивная сцена с Инспектором"));
        }
        const stage = b.querySelector(".try-stage");
        stage.textContent = "";
        stage.appendChild(canvas);
        const p = progress(b);
        if (!api) stage.appendChild(p.box);
        b.classList.add("active");

        try {
            const newApi = await boot(p.update);
            if (currentGen !== requestGen) return; // Stale boot response
            api = newApi;
            if (p.box.parentNode) p.box.remove();

            b.dataset.state = "preparing";
            status(b, t("Preparing the scene…", "Подготовка сцены…"));
            syncTheme();
            const res = call("load", {
                scene: b.dataset.scene,
                snapshot: originals.has(b) && texts.get(b) !== originals.get(b) ? texts.get(b) : undefined,
                select: b.dataset.select || "",
                code: b.dataset.code || "",
                prefabs: b.dataset.prefabs ? JSON.parse(b.dataset.prefabs) : {},
                artifacts: b.dataset.artifacts || ""
            });
            if (res.error) throw new Error(res.error);
            const until = performance.now() + 45000;
            while (true) {
                if (currentGen !== requestGen) return;
                const state = call("state");
                if (state.error) throw new Error(state.error);
                if (state.state?.running && state.state.frames > 0) {
                    const viewport = call("viewport").viewport;
                    if (viewport?.width > 0 && viewport.height > 0) break;
                }
                if (performance.now() > until) throw new Error(t("Timed out waiting for the first game frame.", "Истекло время ожидания первого кадра игры."));
                await new Promise(resolve => setTimeout(resolve, 40));
            }
            b.dataset.state = "ready";
            if (b.dataset.demoId) {
                const inspection = call("inspect", {component: b.dataset.select, dependencies: JSON.parse(b.dataset.requiredAssets || "[]")});
                if (inspection.error) throw new Error(inspection.error);
            }
            b.dataset.state = call("state").state?.paused ? "paused" : "running";
            if (!originals.has(b)) originals.set(b, res.text);
            show(b, res.text, res.values);
            b.querySelector(".try-reset").disabled = false;
            for (const button of b.querySelectorAll("[data-tile-tool]")) button.disabled = false;
            const currentProject = b.querySelector(".try-edited-project");
            if (currentProject) currentProject.disabled = false;
            const events = b.querySelector(".try-events");
            if (events) events.hidden = false;
            const panel = b.querySelector(".try-experiment");
            if (panel) panel.hidden = false;
            watchSound(b);
            if (window.PointerEvent) touch = touchControls(b, stage);
            if ("input" in b.dataset) inputHint(stage);
            status(b, t("Edit a field in the Inspector. Live settings take effect during play. Click the view to control the scene.", "Измените поле в Инспекторе. Параметры с поддержкой редактирования во время игры применяются сразу. Нажмите на сцену для управления."));
        } catch (e) {
            if (currentGen !== requestGen) return;
            release(b);
            active = null;
            b.dataset.state = "failed";
            const retry = b.querySelector(".try-start");
            retry.textContent = t("Retry", "Повторить");
            status(b, (b.dataset.demoId || b.dataset.name) + " · " + e.message, true);
        }
    }

    function saveBlob(blob, name) {
        const a = document.createElement("a");
        a.href = URL.createObjectURL(blob);
        a.download = name;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(a.href), 1000);
    }

    function download(b) {
        saveBlob(new Blob([texts.get(b) || b.dataset.scene], {type: "text/plain"}), (b.dataset.name || "scene") + ".aescene");
        status(b, t("Scene saved without dependencies. Download the current project for scripts and assets.", "Сцена сохранена без зависимостей. Скрипты и ресурсы входят в текущий проект."));
    }

    async function downloadCurrent(b, button) {
        const generation = requestGen;
        button.disabled = true;
        try {
            const snapshot = call("text");
            if (snapshot.error) throw new Error(snapshot.error);
            const scene = snapshot.text;
            const response = await fetch(b.dataset.exampleArchive);
            if (!response.ok) throw new Error("HTTP " + response.status);
            const size = Number(b.dataset.exampleSize);
            if (!Number.isSafeInteger(size) || size <= 0 || size > 64 * 1024 * 1024)
                throw new Error(t("Invalid package size.", "Неверный размер пакета."));
            const bytes = new Uint8Array(size);
            const reader = response.body.getReader();
            let offset = 0;
            try {
                while (true) {
                    const {done, value} = await reader.read();
                    if (done) break;
                    if (active !== b || generation !== requestGen) return;
                    if (value.length > size - offset)
                        throw new Error(t("Package exceeds its declared size.", "Размер пакета превышает заявленный."));
                    bytes.set(value, offset);
                    offset += value.length;
                }
            } finally {
                await reader.cancel();
            }
            if (offset !== size) throw new Error(t("Incomplete package.", "Пакет загружен не полностью."));
            if (active !== b || generation !== requestGen) return;
            const archive = api.editedProject(bytes, b.dataset.exampleDigest, b.dataset.exampleEntry, scene);
            if (archive.error) throw new Error(archive.error);
            saveBlob(new Blob([archive], {type: "application/zip"}), (b.dataset.name || "example") + ".zip");
            status(b, t("Current project downloaded.", "Текущий проект скачан."));
        } catch (error) {
            if (active === b && generation === requestGen)
                status(b, t("Could not export this project: ", "Не удалось скачать проект: ") + error.message, true);
        } finally {
            if (active === b && generation === requestGen) button.disabled = false;
        }
    }

    for (const b of blocks) {
        b.querySelector(".try-events")?.addEventListener("toggle", () => {
            if (b === active) trackEvents(b);
        });
        b.dataset.state = "idle";
        starters.set(b, [...b.querySelector(".try-stage").childNodes]);
        texts.set(b, b.dataset.scene);
        b.querySelector(".try-start").addEventListener("click", () => activate(b));
        const panel = b.querySelector(".try-experiment");
        if (panel) setupExperiments(b, panel);
        b.querySelector(".try-reset").addEventListener("click", () => {
            if (active === b) touch?.cancel();
            if (experiment?.block === b) return stopExperiment(b, true);
            stopExperiment(b, false);
            if (active !== b || !api) return;
            const res = call("reset");
            if (res.error) status(b, res.error, true);
            else show(b, res.text, res.values);
        });
        for (const button of b.querySelectorAll("[data-tile-tool]")) {
            button.addEventListener("click", () => {
                if (active !== b || !api) return;
                const reply = call("tileAuthor", {operation: button.dataset.tileTool});
                status(b, reply.error || button.textContent, !!reply.error);
            });
        }
        b.querySelector(".try-download").addEventListener("click", () => download(b));
        const currentProject = b.querySelector(".try-edited-project");
        currentProject?.addEventListener("click", () => downloadCurrent(b, currentProject));
        const open = b.querySelector(".try-open");
        if (open) open.addEventListener("click", (event) => {
            const here = new URL(b.dataset.exampleManifest, location.href);
            const link = new URL(open.href);
            if (here.protocol !== "https:" || link.protocol !== "aego:" || link.hostname !== "example" || link.searchParams.get("manifest") !== here.href) {
                event.preventDefault();
                status(b, t("This is a local preview. Download the complete project, extract it and open project.aego in Aego.", "Это локальный предпросмотр. Скачайте полный проект, распакуйте его и откройте project.aego в Редакторе."));
                return;
            }
            status(b, t("Aego will ask before downloading the original example.", "Aego запросит разрешение перед загрузкой оригинала."));
        });
        const sound = b.querySelector(".try-sound");
        if (sound) sound.addEventListener("click", () => {
            const st = audio();
            if (active !== b || !st) return;
            if (st.muted || st.running) globalThis.aegoAudioMute(!st.muted);
            setTimeout(() => syncSound(b), 50);
        });
        b.querySelector(".try-copy").addEventListener("click", async () => {
            try {
                await navigator.clipboard.writeText(texts.get(b));
                status(b, t("Scene copied.", "Сцена скопирована."));
            } catch (_) {
                status(b, t("The browser blocked the clipboard", "Браузер заблокировал буфер обмена"), true);
            }
        });
    }

    globalThis.aegoRuntimeCached("try", "aego-docs.wasm").then((warm) => {
        if (!warm || requestGen || !("IntersectionObserver" in window)) return;
        const seen = new IntersectionObserver((list) => {
            for (const it of list) {
                if (requestGen) {
                    seen.disconnect();
                    return;
                }
                if (!it.isIntersecting) continue;
                seen.disconnect();
                activate(it.target.closest(".try"));
                return;
            }
        }, { threshold: 0.35 });
        for (const b of blocks) seen.observe(b.querySelector(".try-stage"));
    });
})();
