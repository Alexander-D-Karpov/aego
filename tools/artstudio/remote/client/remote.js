(() => {
  "use strict";
  const { tr, getDeviceId, detectDeviceName, initThemeAndLang, createColorState, hexToRgba, rgbToHex, hsvToHex, hexToHsv, createToolSync, createGestureEngine, createPlaybackController, bindShortcuts } = window.AegoRemote;
  const qs = (id) => document.getElementById(id);

  let editingBlocked = false;
  initThemeAndLang(() => {
    if (editingBlocked) setEditingBlocked(true, tr("recoveryPending"), tr("recoverMsg"));
  });

  const cv = qs("cv"), ctx = cv.getContext("2d");
  const statusEl = qs("status"), bannerEl = qs("banner"), tabsEl = qs("tabs");
  const swatchesEl = qs("swatches"), layersEl = qs("layers"), framesEl = qs("frames");
  const previewImg = qs("preview-img"), gridEl = qs("grid"), cursorEl = qs("brush-cursor"), coordEl = qs("coord-info");

  let sessionId = localStorage.getItem("aego_remote_sid") || "";
  const sendSocket = window.AegoRemote.createCommandSocket(() => sessionId);
  let doc = null, tool = "pencil", brushSize = 1, zoom = 8, showGrid = true;
  let filled = false, pixelPerfect = true, roundBrush = false, mirrorX = false, mirrorY = false, penOnly = false, onionSkin = false;
  let hue = 358, sat = 0.59, val = 1.0, color = "#ff696e";
  let activeButton = 0; // 0 = Primary (LMB), 2 = Secondary (RMB)
  let lastStrokePressure = 1;
  const maxPendingPoints = 2048;
  let strokeId = "", seq = 0, cmdSeq = 0, activePointer = null;
  let cmdQueue = Promise.resolve(), pendingPts = [], flushScheduled = false, moveInFlight = false;
  let stateGen = 0, inFlightCmds = 0;
  const touches = new Map();
  let pinch = null;

  const gesture = createGestureEngine(cv, ctx);

  function renderPickerFromHsv() {
    color = hsvToHex(hue, sat, val);
    qs("sv-box").style.background = `hsl(${hue}, 100%, 50%)`;
    qs("sv-thumb").style.left = (sat * 100) + "%";
    qs("sv-thumb").style.top = ((1 - val) * 100) + "%";
    qs("hue-thumb").style.left = ((hue / 360) * 100) + "%";
    const dot = qs("live-color-dot"); if (dot) dot.style.background = color;
    qs("hex-input").value = color;
    swatchesEl.querySelectorAll(".swatch").forEach(el => {
      el.classList.toggle("active", el.dataset.hex === color.toLowerCase());
    });
  }
  function applyHsvToPicker(hex) {
    const hsv = hexToHsv(hex);
    if (hsv.s > 1e-4 && hsv.v > 1e-4) hue = hsv.h;
    sat = hsv.s; val = hsv.v;
    renderPickerFromHsv();
  }

  const toolSync = createToolSync(() => sessionId, () => doc, (ts) => {
    if (ts.tool && ts.tool !== tool) {
      tool = ts.tool;
      document.querySelectorAll(".tool-btn").forEach((b) => b.classList.toggle("active", b.dataset.tool === tool));
    }
    if (ts.primary) colorState.setPrimary(ts.primary, false);
    if (ts.secondary) colorState.setSecondary(ts.secondary, false);
    applyHsvToPicker(colorState.activeColor);
    if (ts.size) setBrushSize(ts.size, false);
    if (typeof ts.round === "boolean") { roundBrush = ts.round; if (qs("opt-round")) qs("opt-round").classList.toggle("active", roundBrush); }
    if (typeof ts.filled === "boolean") { filled = ts.filled; qs("opt-fill").classList.toggle("active", filled); }
    if (typeof ts.pixelPerfect === "boolean") { pixelPerfect = ts.pixelPerfect; qs("opt-pp").classList.toggle("active", pixelPerfect); }
    if (typeof ts.mirrorX === "boolean") { mirrorX = ts.mirrorX; qs("opt-mx").classList.toggle("active", mirrorX); }
    if (typeof ts.mirrorY === "boolean") { mirrorY = ts.mirrorY; qs("opt-my").classList.toggle("active", mirrorY); }
    if (typeof ts.onion === "boolean" && ts.onion !== onionSkin) {
      onionSkin = ts.onion;
      if (qs("opt-onion")) qs("opt-onion").classList.toggle("active", onionSkin);
    }
  });

  function pushToolState() {
    toolSync.push({
      tool,
      primary: colorState.primary,
      secondary: colorState.secondary,
      size: brushSize,
      round: roundBrush,
      filled,
      pixelPerfect,
      mirrorX,
      mirrorY,
      onion: onionSkin,
    });
  }

  const colorState = createColorState((cs, changed) => {
    color = cs.activeColor;
    if (changed) pushToolState();
  });
  colorState.syncUI();

  function syncColorUI(notify = true) {
    renderPickerFromHsv();
    colorState.setActive(color, notify);
  }
  function setColorHex(hex, notify = true) {
    applyHsvToPicker(hex);
    colorState.setActive(color, notify);
  }

  if (qs("swatch-primary")) qs("swatch-primary").onclick = () => { colorState.setSlot("primary"); applyHsvToPicker(colorState.primary); };
  if (qs("swatch-secondary")) qs("swatch-secondary").onclick = () => { colorState.setSlot("secondary"); applyHsvToPicker(colorState.secondary); };
  if (qs("btn-swap-colors")) qs("btn-swap-colors").onclick = () => { colorState.swap(true); applyHsvToPicker(colorState.activeColor); };

  function bindDrag(el, fn) {
    let pid = null;
    el.addEventListener("pointerdown", (e) => { pid = e.pointerId; el.setPointerCapture(pid); fn(e); });
    el.addEventListener("pointermove", (e) => { if (e.pointerId === pid) fn(e); });
    el.addEventListener("pointerup", (e) => { if (e.pointerId === pid) pid = null; });
    el.addEventListener("pointercancel", (e) => { if (e.pointerId === pid) pid = null; });
  }
  bindDrag(qs("sv-box"), (e) => {
    const r = qs("sv-box").getBoundingClientRect();
    sat = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
    val = Math.max(0, Math.min(1, 1 - (e.clientY - r.top) / r.height));
    syncColorUI(true);
  });
  bindDrag(qs("hue-bar"), (e) => {
    const r = qs("hue-bar").getBoundingClientRect();
    hue = Math.max(0, Math.min(359.9, ((e.clientX - r.left) / r.width) * 360));
    syncColorUI(true);
  });
  qs("hex-input").onchange = (e) => {
    if (/^#[0-9a-f]{6}$/i.test(e.target.value)) setColorHex(e.target.value, true);
    else applyHsvToPicker(colorState.activeColor);
  };
  applyHsvToPicker(colorState.primary);

  function setBrushSize(sz, notify = true) {
    brushSize = Math.max(1, Math.min(64, Math.round(sz)));
    qs("size-val").textContent = String(brushSize);
    qs("size-presets").querySelectorAll("button").forEach(b => {
      b.classList.toggle("active", Number(b.dataset.sz) === brushSize);
    });
    if (notify) pushToolState();
  }
  qs("sz-dec").onclick = () => setBrushSize(brushSize - 1, true);
  qs("sz-inc").onclick = () => setBrushSize(brushSize + 1, true);
  qs("size-presets").querySelectorAll("button").forEach(b => {
    b.onclick = () => setBrushSize(Number(b.dataset.sz), true);
  });

  qs("toggle-side").onclick = () => qs("side").classList.toggle("open");
  qs("opt-fill").onclick = () => { filled = !filled; qs("opt-fill").classList.toggle("active", filled); pushToolState(); };
  qs("opt-pp").onclick = () => { pixelPerfect = !pixelPerfect; qs("opt-pp").classList.toggle("active", pixelPerfect); pushToolState(); };
  if (qs("opt-round")) qs("opt-round").onclick = () => { roundBrush = !roundBrush; qs("opt-round").classList.toggle("active", roundBrush); pushToolState(); };
  qs("opt-mx").onclick = () => { mirrorX = !mirrorX; qs("opt-mx").classList.toggle("active", mirrorX); pushToolState(); };
  qs("opt-my").onclick = () => { mirrorY = !mirrorY; qs("opt-my").classList.toggle("active", mirrorY); pushToolState(); };
  qs("opt-pen").onclick = () => { penOnly = !penOnly; qs("opt-pen").classList.toggle("active", penOnly); };

  document.querySelectorAll(".tool-btn").forEach((b) => {
    b.onclick = () => {
      tool = b.dataset.tool;
      document.querySelectorAll(".tool-btn").forEach(x => x.classList.toggle("active", x === b));
      pushToolState();
    };
  });

  function showBanner(msg) {
    if (!msg) { bannerEl.hidden = true; bannerEl.textContent = ""; return; }
    bannerEl.textContent = msg;
    bannerEl.hidden = false;
  }

  function applyZoom() {
    if (!doc) return;
    cv.style.width = (doc.width * zoom) + "px";
    cv.style.height = (doc.height * zoom) + "px";
    gridEl.style.backgroundSize = zoom + "px " + zoom + "px";
    gridEl.style.display = (showGrid && zoom >= 5) ? "block" : "none";
    qs("zoom-val").textContent = Math.round(zoom * 100) + "%";
  }
  function fitCanvas() {
    if (!doc) return;
    const r = qs("viewport").getBoundingClientRect();
    zoom = Math.max(1, Math.min(32, Math.floor(Math.min((r.width - 28) / doc.width, (r.height - 28) / doc.height))));
    applyZoom();
  }
  window.addEventListener("resize", fitCanvas);
  qs("btn-zin").onclick = () => { zoom = Math.min(32, zoom + 1); applyZoom(); };
  qs("btn-zout").onclick = () => { zoom = Math.max(1, zoom - 1); applyZoom(); };
  qs("btn-fit").onclick = fitCanvas;
  qs("btn-grid").onclick = () => { showGrid = !showGrid; qs("btn-grid").classList.toggle("active", showGrid); applyZoom(); };

  function makeBrush() {
    const fgHex = activeButton === 2 ? colorState.secondary : colorState.primary;
    const bgHex = activeButton === 2 ? colorState.primary : colorState.secondary;
    return {
      size: brushSize,
      pixelPerfect,
      round: roundBrush,
      mirrorX,
      mirrorY,
      paint: { color: hexToRgba(fgHex) },
      background: { color: hexToRgba(bgHex) }
    };
  }

  function enqueue(fn) {
    cmdQueue = cmdQueue.then(fn, fn);
    return cmdQueue;
  }

  async function pairIfNeeded() {
    const m = location.hash.match(/nonce=([0-9a-f]+)/i);
    if (m) {
      const nonce = m[1];
      history.replaceState(null, "", location.pathname);
      statusEl.textContent = tr("awaitApproval");
      const r = await fetch("/api/art/pair", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ nonce, deviceName: detectDeviceName(), deviceId: getDeviceId() })
      });
      const j = await r.json();
      if (!j.ok) { showBanner(tr("pairFailed") + (j.error || r.status)); statusEl.textContent = tr("disconnected"); return false; }
      sessionId = j.sessionId;
      serverGeneration = "";
      localStorage.removeItem("aego_remote_generation");
      localStorage.setItem("aego_remote_sid", sessionId);
    }
    if (!sessionId) { showBanner(tr("scanQR")); statusEl.textContent = tr("notPaired"); return false; }
    return true;
  }

  function renderTabs(tabs, activeKey, mode) {
    async function selectView(mode, documentKey) {
      playback.stop();
      const response = await fetch("/api/art/select", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ sessionId, documentKey, mode })
      });
      if (!response.ok) { showBanner(await response.text()); return; }
      await refreshState();
    }
    tabsEl.innerHTML = "";
    const follow = document.createElement("button");
    follow.className = "doc-pill" + (mode === "follow" ? " active" : "");
    follow.textContent = tr("follow");
    follow.onclick = () => selectView("follow", "");
    tabsEl.appendChild(follow);
    (tabs || []).forEach((t) => {
      const b = document.createElement("button");
      b.className = "doc-pill" + (t.key === activeKey ? " active" : "");
      if (t.dirty) {
        const dot = document.createElement("span");
        dot.className = "doc-dot";
        b.appendChild(dot);
      }
      b.appendChild(document.createTextNode(t.name));
      b.title = tr("pin");
      b.onclick = () => selectView("pin", t.key);
      tabsEl.appendChild(b);
    });
  }

  function renderPalette(pal) {
    swatchesEl.innerHTML = "";
    const list = (pal && pal.length) ? pal : [
      {color:{R:255,G:255,B:255,A:255}},{color:{R:17,G:24,B:39,A:255}},{color:{R:239,G:68,B:68,A:255}},
      {color:{R:249,G:115,B:22,A:255}},{color:{R:250,G:204,B:21,A:255}},{color:{R:34,G:197,B:94,A:255}},
      {color:{R:6,G:182,B:212,A:255}},{color:{R:59,G:130,B:246,A:255}},{color:{R:139,G:92,B:246,A:255}},
      {color:{R:236,G:72,B:153,A:255}},{color:{R:148,G:163,B:184,A:255}},{color:{R:0,G:0,B:0,A:255}}
    ];
    list.forEach((sw) => {
      const c = sw.color || sw;
      if ((c.A ?? c.a ?? 255) === 0) return;
      const hex = rgbToHex(c).toLowerCase();
      const b = document.createElement("button");
      b.className = "swatch" + (hex === color.toLowerCase() ? " active" : "");
      b.dataset.hex = hex;
      b.style.background = hex;
      b.onclick = () => { colorState.setSlot("primary"); setColorHex(hex, true); };
      b.oncontextmenu = (e) => { e.preventDefault(); colorState.setSlot("secondary"); setColorHex(hex, true); };
      swatchesEl.appendChild(b);
    });
  }

  async function fetchFrame(snapshot, id, thumbnail, signal) {
    const query = new URLSearchParams({frame: id, documentGeneration: snapshot.documentGeneration,
      revision: snapshot.revision, channel: snapshot.channel, thumbnail: thumbnail ? "1" : "0"});
    const response = await fetch("/api/art/state?" + query, {
      headers: {"X-Session-ID": sessionId, "X-Art-Generation": serverGeneration}, signal});
    if (!response.ok || response.headers.get("Content-Type") !== "image/png") throw new Error("Frame unavailable");
    return response.blob();
  }

  let thumbObserver, thumbController;
  const playback = createPlaybackController({
    fetchFrame,
    cv, ctx, schedulePreviewUpdate, framesEl,
    getDoc: () => doc,
    getSessionId: () => sessionId,
    refreshState: () => refreshState(),
  });

  function renderLayersAndFrames(j) {
    layersEl.innerHTML = "";
    const layers = j.layers || [];
    const activeLayerIdx = layers.findIndex((l) => l.id === j.layer);
    const activeLayer = activeLayerIdx >= 0 ? layers[activeLayerIdx] : null;

    const opSlider = qs("layer-opacity"), opVal = qs("layer-opacity-val");
    if (opSlider && opVal) {
      const curOp = activeLayer ? (activeLayer.opacity ?? 255) : 255;
      opSlider.value = String(curOp);
      opSlider.disabled = editingBlocked || !activeLayer;
      opVal.textContent = Math.round((curOp * 100) / 255) + "%";
    }
    const setDis = (id, d) => { const el = qs(id); if (el) el.disabled = d; };
    setDis("btn-layer-add", editingBlocked);
    setDis("btn-layer-dup", editingBlocked || !activeLayer);
    setDis("btn-layer-up", editingBlocked || activeLayerIdx < 0 || activeLayerIdx >= layers.length - 1);
    setDis("btn-layer-down", editingBlocked || activeLayerIdx <= 0);
    setDis("btn-layer-merge", editingBlocked || activeLayerIdx <= 0);
    setDis("btn-layer-del", editingBlocked || layers.length <= 1);

    [...layers].reverse().forEach((l) => {
      const row = document.createElement("div");
      row.className = "layer-row";

      const eye = document.createElement("button");
      const vis = l.visible !== false;
      eye.className = "layer-eye" + (vis ? "" : " is-hidden");
      eye.title = vis ? "Hide layer" : "Show layer";
      const eyeImg = document.createElement("img");
      eyeImg.src = vis ? "icons/eye.svg" : "icons/eye-off.svg";
      eyeImg.alt = vis ? "Visible" : "Hidden";
      eye.appendChild(eyeImg);
      eye.onclick = async () => {
        if (editingBlocked) return;
        await sendCmd({ kind: "op", operation: { kind: "set-layer", layer: l.id, layerValue: Object.assign({}, l, { visible: !vis }) } });
        await refreshState();
      };

      const b = document.createElement("button");
      b.className = "item-btn" + (l.id === j.layer ? " active" : "");
      const opPct = Math.round(((l.opacity ?? 255) * 100) / 255);
      b.innerHTML = `<span class="layer-name"></span><span class="layer-op-tag">${opPct}%</span>`;
      b.querySelector(".layer-name").textContent = l.name || l.id;
      b.onclick = async () => {
        await fetch("/api/art/select", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ sessionId, documentKey: j.documentKey, documentGeneration: j.documentGeneration, layer: l.id })
        });
        refreshState();
      };
      b.ondblclick = async () => {
        if (editingBlocked) return;
        const nextName = prompt("Layer name:", l.name || l.id);
        if (!nextName || nextName.trim() === "" || nextName.trim() === (l.name || l.id)) return;
        await sendCmd({ kind: "op", operation: { kind: "set-layer", layer: l.id, layerValue: Object.assign({}, l, { name: nextName.trim() }) } });
        await refreshState();
      };

      row.appendChild(eye);
      row.appendChild(b);
      layersEl.appendChild(row);
    });

    const frames = j.frames || [];
    const tlEl = qs("timeline");
    if (tlEl) tlEl.classList.toggle("is-anim", frames.length > 1);
    const animBtn = qs("btn-add-anim");
    if (animBtn) animBtn.hidden = frames.length > 1;
    thumbObserver?.disconnect();
    thumbController?.abort();
    thumbController = new AbortController();
    const {signal} = thumbController;
    const queue = [];
    let loading = false;
    thumbObserver = new IntersectionObserver(async entries => {
      for (const entry of entries) {
        if (entry.isIntersecting) {
          thumbObserver.unobserve(entry.target);
          queue.push(entry.target);
        }
      }
      if (loading) return;
      loading = true;
      try {
        while (queue.length && !signal.aborted) {
          const img = queue.shift();
          try {
            const blob = await fetchFrame(j, img.dataset.frame, true, signal);
            if (signal.aborted) return;
            const url = URL.createObjectURL(blob);
            img.onload = img.onerror = () => URL.revokeObjectURL(url);
            img.src = url;
          } catch { /* A changed revision is picked up at the next state poll. */ }
        }
      } finally { loading = false; }
    }, {root: framesEl});
    const curIdx = frames.findIndex((f) => f.id === j.frame);
    const cntEl = qs("frame-counter");
    if (cntEl) cntEl.textContent = frames.length ? `${curIdx >= 0 ? curIdx + 1 : 1} / ${frames.length}` : "0 / 0";
    setDis("btn-frame-prev", frames.length < 2);
    setDis("btn-frame-next", frames.length < 2);
    setDis("btn-frame-del", editingBlocked || frames.length <= 1);
    framesEl.innerHTML = "";
    frames.forEach((f, idx) => {
      const b = document.createElement("button");
      b.className = "frame-btn" + (f.id === j.frame ? " active" : "");
      const ms = f.durationMS || f.durationMs || f.duration || 100;
      b.innerHTML = `<img class="frame-thumb" alt=""><span class="frame-meta"><span class="frame-num">${idx + 1}</span><span class="frame-ms">${ms}ms</span></span>`;
      const imgEl = b.querySelector(".frame-thumb");
      if (f.id === j.frame) imgEl.src = j.png;
      else { imgEl.dataset.frame = f.id; thumbObserver.observe(imgEl); }
      b.onclick = async () => {
        playback.stop();
        await fetch("/api/art/select", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ sessionId, documentKey: j.documentKey, documentGeneration: j.documentGeneration, frame: f.id })
        });
        refreshState();
      };
      framesEl.appendChild(b);
    });
  }

  let serverGeneration = localStorage.getItem("aego_remote_generation") || "";
  let stateETag = "", nextPoll = 0, appliedPoll = 0;
  async function refreshState(force = false) {
    if (!sessionId) return;
    if (!force && (strokeId || activePointer !== null || inFlightCmds > 0)) return;
    const gen = stateGen, poll = ++nextPoll;
    try {
      const headers = {"X-Session-ID": sessionId};
      if (serverGeneration) headers["X-Art-Generation"] = serverGeneration;
      if (!force && stateETag) headers["If-None-Match"] = stateETag;
      const r = await fetch("/api/art/state" + (onionSkin ? "?onion=1" : ""), {headers, cache: "no-store"});
      if (gen !== stateGen || poll < appliedPoll) return;
      if (r.status === 304) {
        if (doc && statusEl.textContent === tr("reconnecting")) {
          statusEl.textContent = doc.pendingRecovery ? tr("recoveryPending") : tr("connected") + (doc.dirty ? " *" : "");
        }
        return;
      }
      const j = await r.json();
      if (poll < appliedPoll || gen !== stateGen || (!force && (strokeId || activePointer !== null || inFlightCmds > 0))) return;
      appliedPoll = poll;
      if (!j.ok) {
        const message = tr(["revoked", "server_restarted"].includes(j.state) ? j.state : "disconnected");
        doc = null;
        showBanner(message);
        statusEl.textContent = message;
        return;
      }
      serverGeneration = r.headers.get("X-Art-Generation") || "";
      if (serverGeneration) localStorage.setItem("aego_remote_generation", serverGeneration);
      stateETag = r.headers.get("ETag") || "";
      renderTabs(j.tabs, j.documentKey, j.mode);
      if (j.empty) { doc = null; showBanner(tr("openDoc")); statusEl.textContent = tr("waitingDoc"); return; }
      const first = !doc || doc.width !== j.width || doc.height !== j.height || doc.documentKey !== j.documentKey;
      doc = j;
      if (cv.width !== j.width || cv.height !== j.height) { cv.width = j.width; cv.height = j.height; }
      if (first) fitCanvas();
      qs("dim-info").textContent = j.width + "×" + j.height;
      renderPalette(j.palette);
      renderLayersAndFrames(j);
      if (j.toolState) toolSync.applyIncoming(j.toolState);
      if (j.png && !playback.isPlaying()) {

        const img = new Image();
        img.onload = () => {
          if (doc !== j || gen !== stateGen || strokeId || activePointer !== null || inFlightCmds > 0) return;
          ctx.clearRect(0, 0, cv.width, cv.height);
          ctx.drawImage(img, 0, 0);
          schedulePreviewUpdate();
        };
        img.src = j.png;
      }
      const op = qs("onion-prev"), on = qs("onion-next");
      if (op) { op.hidden = !(onionSkin && j.prevPng); if (onionSkin && j.prevPng) op.src = j.prevPng; }
      if (on) { on.hidden = !(onionSkin && j.nextPng); if (onionSkin && j.nextPng) on.src = j.nextPng; }
      if (j.pendingRecovery || j.error) {
        setEditingBlocked(true, tr("recoveryPending"), j.error || tr("recoverMsg"));
        showBanner(j.error || tr("recoverMsg"));
        statusEl.textContent = tr("recoveryPending");
      } else {
        setEditingBlocked(false);
        showBanner("");
        statusEl.textContent = j.dirty ? tr("connected") + " *" : tr("connected");
      }
    } catch (_) {
      if (gen === stateGen && poll >= appliedPoll) statusEl.textContent = tr("reconnecting");
    }
  }

  let previewRaf = 0;
  function schedulePreviewUpdate() {
    if (previewRaf) return;
    previewRaf = requestAnimationFrame(() => {
      previewRaf = 0;
      if (!doc) return;
      const scale = Math.min(1, 256 / Math.max(cv.width, cv.height));
      const w = Math.max(1, Math.round(cv.width * scale)), h = Math.max(1, Math.round(cv.height * scale));
      if (previewImg.width !== w || previewImg.height !== h) {
        previewImg.width = w;
        previewImg.height = h;
      }
      const thumb = previewImg.getContext("2d");
      thumb.imageSmoothingEnabled = false;
      thumb.clearRect(0, 0, w, h);
      thumb.drawImage(cv, 0, 0, w, h);
    });
  }
  function applyDeltas(deltas) {
    if (!deltas || !deltas.length) return;
    for (const d of deltas) {
      const bin = atob(d.rgba);
      const arr = new Uint8ClampedArray(bin.length);
      for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
      ctx.putImageData(new ImageData(arr, 16, 16), d.tileX * 16, d.tileY * 16);
    }
    schedulePreviewUpdate();
  }

  function sendCmd(extra) {
    if (!doc || !sessionId) return Promise.resolve(null);
    const target = doc;
    stateETag = "";
    inFlightCmds++;
    stateGen++;
    return enqueue(async () => {
      try {
        if (!doc || !sessionId) return null;
        if (doc.documentKey !== target.documentKey || doc.documentGeneration !== target.documentGeneration) return null;
        const payload = JSON.stringify(Object.assign({
          protocolVersion: 2, sessionId, documentGeneration: target.documentGeneration, documentKey: target.documentKey, documentId: target.documentId,
          commandId: "cmd-" + Date.now() + "-" + (++cmdSeq), baseRevision: String(doc.revision),
          frame: target.frame, layer: target.layer, channel: target.channel
        }, extra));
        const post = async () => {
          const r = await fetch("/api/art/command", {
            method: "POST", headers: { "Content-Type": "application/json" }, body: payload
          });
          return r.json();
        };
        let ack;
        try { ack = await sendSocket(payload); }
        catch { ack = await post(); } // A lost acknowledgement retries the same command identity.
        if (!doc || doc.documentGeneration !== target.documentGeneration || doc.documentKey !== target.documentKey) return ack;
        if (ack.revision && !ack.duplicate) doc.revision = ack.revision;
        if (ack.duplicate) {await refreshState(true); return ack;}
        if (!ack.ok && ack.state === "revision_conflict") await refreshState(true);
        const isMidStroke = strokeId && (tool === "pencil" || tool === "eraser") && extra.kind !== "stroke-end" && extra.kind !== "stroke-cancel";
        if (ack.tileDeltas && !isMidStroke) applyDeltas(ack.tileDeltas);
        if (ack.ok) {
          setEditingBlocked(false);
          showBanner("");
          statusEl.textContent = ack.dirty ? tr("connected") + " *" : tr("connected");
        } else if (ack.message) {
          showBanner(ack.message);
          statusEl.textContent = ack.message;
          if (ack.message.toLowerCase().includes("recover")) setEditingBlocked(true, tr("recoveryPending"), tr("recoverMsg"));
        } else {
          await refreshState(true);
        }
        return ack;
      } finally {
        inFlightCmds = Math.max(0, inFlightCmds - 1);
      }
    });
  }

  function canvasPt(ev, fallbackPressure = 1) {
    const r = cv.getBoundingClientRect();
    return {
      x: Math.max(0, Math.min(cv.width - 1, Math.floor((ev.clientX - r.left) * cv.width / r.width))),
      y: Math.max(0, Math.min(cv.height - 1, Math.floor((ev.clientY - r.top) * cv.height / r.height))),
      pressure: ev.pointerType === "pen" && ev.pressure > 0 && qs("pressure-enabled").checked
        ? Math.pow(Math.min(1, ev.pressure), Number(qs("pressure-curve").value)) : fallbackPressure
    };
  }

  function updateBrushCursor(pt) {
    if (!doc || !pt) { cursorEl.hidden = true; return; }
    const sz = (tool === "eyedropper" || tool === "fill") ? 1 : Math.max(1, brushSize);
    const half = Math.floor(sz / 2);
    cursorEl.hidden = false;
    cursorEl.style.left = ((pt.x - half) * zoom) + "px";
    cursorEl.style.top = ((pt.y - half) * zoom) + "px";
    cursorEl.style.width = (sz * zoom) + "px";
    cursorEl.style.height = (sz * zoom) + "px";
    cursorEl.style.borderRadius = (roundBrush && sz > 1 && tool !== "eyedropper" && tool !== "fill") ? "50%" : "0";
    if (coordEl) coordEl.textContent = pt.x + "," + pt.y;
  }

  let recoveryPollTimer = 0;
  function setEditingBlocked(blocked, title, subtitle) {
    editingBlocked = !!blocked;
    const shell = document.querySelector(".shell");
    if (shell) shell.classList.toggle("is-blocked", editingBlocked);
    const ov = qs("lock-overlay");
    if (ov) {
      ov.hidden = !editingBlocked;
      if (editingBlocked) {
        if (qs("lock-title")) qs("lock-title").textContent = title || tr("recoveryPending");
        if (qs("lock-sub")) qs("lock-sub").textContent = subtitle || tr("recoverMsg");
      }
    }
    if (editingBlocked) {
      cursorEl.hidden = true;
      strokeId = ""; activePointer = null; pendingPts = []; moveInFlight = false; gesture.clear();
    }
    if (editingBlocked && !recoveryPollTimer) {
      recoveryPollTimer = setInterval(() => {
        if (editingBlocked) refreshState();
        else { clearInterval(recoveryPollTimer); recoveryPollTimer = 0; }
      }, 1500);
    } else if (!editingBlocked && recoveryPollTimer) {
      clearInterval(recoveryPollTimer);
      recoveryPollTimer = 0;
    }
    for (const id of ["btn-undo", "btn-redo", "btn-save"]) {
      const b = qs(id);
      if (b) b.disabled = editingBlocked || (id === "btn-save" ? !doc?.permissions?.canSave : !doc?.permissions?.canDraw);
    }
  }

  function pushPendingPt(pt) {
    const prev = pendingPts.length ? pendingPts[pendingPts.length - 1] : null;
    if (prev && prev.x === pt.x && prev.y === pt.y && prev.pressure === pt.pressure) return;
    if (pendingPts.length >= maxPendingPoints) {
      finishActiveStroke(true);
      showBanner(tr("strokeBacklog"));
      return;
    }
    lastStrokePressure = pt.pressure;
    pendingPts.push(pt);
    gesture.point(pt);
  }

  function flushMove() {
    flushScheduled = false;
    if (!strokeId || !pendingPts.length || moveInFlight) return;
    const sid = strokeId;
    const pts = pendingPts.splice(0, 64);
    seq++;
    moveInFlight = true;
    sendCmd({ kind: "stroke-points", strokeId: sid, sequence: seq, tool, brush: makeBrush(), filled, points: pts })
      .finally(() => {
        if (strokeId !== sid) return;
        moveInFlight = false;
        if (pendingPts.length) flushMove();
      });
  }

  cv.addEventListener("contextmenu", (e) => e.preventDefault());
  cv.addEventListener("pointerdown", (ev) => {
    if (!doc || editingBlocked) return;
    if (ev.pointerType === "touch") {
      touches.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
      if (touches.size === 2) {
        if (strokeId) {
          const sid = strokeId; strokeId = ""; activePointer = null; pendingPts = []; gesture.clear();
          sendCmd({ kind: "stroke-cancel", strokeId: sid, sequence: ++seq });
        }
        const [a, b] = [...touches.values()];
        pinch = { dist: Math.hypot(a.x - b.x, a.y - b.y), zoom };
        return;
      }
    }
    if (activePointer !== null || pinch) return;
    if (penOnly && ev.pointerType !== "pen") return;

    if (ev.pointerType === "mouse" && ev.button !== 0 && ev.button !== 2) return;
    activeButton = ev.button === 2 ? 2 : 0;
    const pt = canvasPt(ev);
    updateBrushCursor(pt);

    if (tool === "eyedropper") {
      const px = ctx.getImageData(pt.x, pt.y, 1, 1).data;
      if (px[3] > 0) {
        const picked = rgbToHex({ r: px[0], g: px[1], b: px[2] });
        if (activeButton === 2) { colorState.setSlot("secondary"); setColorHex(picked, true); }
        else { colorState.setSlot("primary"); setColorHex(picked, true); }
      }
      return;
    }
    if (tool === "fill") {
      sendCmd({ kind: "op", operation: { kind: "fill", points: [{ X: pt.x, Y: pt.y }], brush: makeBrush() } });
      return;
    }

    stateGen++;
    activePointer = ev.pointerId;
    try { cv.setPointerCapture(ev.pointerId); } catch (_) {}
    strokeId = "s-" + Date.now() + "-" + (++cmdSeq);
    seq = 1;
    lastStrokePressure = pt.pressure;
    pendingPts = [];
    if (tool === "pencil" || tool === "eraser") {
      const drawColor = activeButton === 2 ? colorState.secondary : colorState.primary;
      gesture.begin({ size: brushSize, erase: tool === "eraser", pixelPerfect, round: roundBrush, mirrorX, mirrorY, color: drawColor }, pt);
    } else {
      gesture.clear();
    }
    const sid = strokeId;
    moveInFlight = true;
    sendCmd({ kind: "stroke-begin", strokeId: sid, sequence: seq, tool, brush: makeBrush(), filled, points: [pt] })
      .finally(() => {
        if (strokeId !== sid) return;
        moveInFlight = false;
        if (pendingPts.length) flushMove();
      });
  });

  cv.addEventListener("pointermove", (ev) => {
    if (ev.pointerType === "touch" && touches.has(ev.pointerId)) {
      touches.set(ev.pointerId, { x: ev.clientX, y: ev.clientY });
      if (pinch && touches.size >= 2) {
        const [a, b] = [...touches.values()];
        zoom = Math.max(1, Math.min(32, Math.round(pinch.zoom * Math.hypot(a.x - b.x, a.y - b.y) / Math.max(1, pinch.dist))));
        applyZoom();
        return;
      }
    }
    if (editingBlocked) { cursorEl.hidden = true; return; }
    if (doc) updateBrushCursor(canvasPt(ev));
    if (ev.pointerId !== activePointer || !strokeId) return;
    if (ev.pointerType === "mouse" && ev.buttons === 0) { endStroke(ev, false); return; }
    const raw = ev.getCoalescedEvents ? ev.getCoalescedEvents() : null;
    const evs = (raw && raw.length) ? raw : [ev];
    for (const e of evs) {
      if (!strokeId) break;
      pushPendingPt(canvasPt(e));
    }
    if (!flushScheduled && !moveInFlight && pendingPts.length) {
      flushScheduled = true;
      queueMicrotask(flushMove);
    }
  });

  function finishActiveStroke(cancel) {
    if (!strokeId) return;
    const sid = strokeId;
    const leftover = cancel ? [] : pendingPts.splice(0);
    pendingPts = [];
    flushScheduled = false;
    moveInFlight = false;
    strokeId = ""; activePointer = null; gesture.clear();
    touches.clear(); pinch = null;
    if (!cancel && leftover.length) {
      for (let i = 0; i < leftover.length; i += 64) {
        sendCmd({ kind: "stroke-points", strokeId: sid, sequence: ++seq, tool, brush: makeBrush(), filled, points: leftover.slice(i, i + 64) });
      }
    }
    sendCmd({ kind: cancel ? "stroke-cancel" : "stroke-end", strokeId: sid, sequence: ++seq });
  }
  function endStroke(ev, cancel) {
    if (ev.pointerType === "touch") { touches.delete(ev.pointerId); if (touches.size < 2) pinch = null; }
    if (ev.pointerId !== activePointer || !strokeId) return;
    if (!cancel) pushPendingPt(canvasPt(ev, ev.pointerType === "pen" && qs("pressure-enabled").checked ? lastStrokePressure : 1));
    finishActiveStroke(cancel);
  }
  cv.addEventListener("pointerup", (ev) => endStroke(ev, false));
  cv.addEventListener("pointercancel", (ev) => endStroke(ev, true));
  cv.addEventListener("lostpointercapture", (ev) => { if (ev.pointerId === activePointer) finishActiveStroke(true); });
  window.addEventListener("blur", () => finishActiveStroke(true));
  document.addEventListener("visibilitychange", () => { if (document.hidden) finishActiveStroke(true); });
  cv.addEventListener("pointerleave", () => { if (activePointer === null) { cursorEl.hidden = true; if (coordEl) coordEl.textContent = ""; } });

  qs("btn-undo").onclick = () => sendCmd({ kind: "undo" }).then(refreshState);
  qs("btn-redo").onclick = () => sendCmd({ kind: "redo" }).then(refreshState);
  qs("btn-save").onclick = () => sendCmd({ kind: "save" });

  // --- Layers toolbar ---
  if (qs("btn-layer-add")) qs("btn-layer-add").onclick = async () => {
    if (!doc || editingBlocked) return;
    const n = (doc.layers ? doc.layers.length : 0) + 1;
    await sendCmd({ kind: "op", operation: { kind: "add-layer", name: "Layer " + n, layerKind: "raster" } });
    await refreshState();
  };
  if (qs("btn-layer-dup")) qs("btn-layer-dup").onclick = async () => {
    if (!doc || editingBlocked || !doc.layer) return;
    await sendCmd({ kind: "op", operation: { kind: "duplicate-layer", layer: doc.layer } });
    await refreshState();
  };
  if (qs("btn-layer-up")) qs("btn-layer-up").onclick = async () => {
    if (!doc || editingBlocked || !doc.layer) return;
    await sendCmd({ kind: "op", operation: { kind: "move-layer", layer: doc.layer, offset: 1 } });
    await refreshState();
  };
  if (qs("btn-layer-down")) qs("btn-layer-down").onclick = async () => {
    if (!doc || editingBlocked || !doc.layer) return;
    await sendCmd({ kind: "op", operation: { kind: "move-layer", layer: doc.layer, offset: -1 } });
    await refreshState();
  };
  if (qs("btn-layer-merge")) qs("btn-layer-merge").onclick = async () => {
    if (!doc || editingBlocked || !doc.layer) return;
    await sendCmd({ kind: "op", operation: { kind: "merge-down", layer: doc.layer } });
    await refreshState();
  };
  if (qs("btn-layer-del")) qs("btn-layer-del").onclick = async () => {
    if (!doc || editingBlocked || !doc.layers || doc.layers.length <= 1) return;
    await sendCmd({ kind: "op", operation: { kind: "delete-layer", layer: doc.layer } });
    await refreshState();
  };
  if (qs("layer-opacity")) {
    const sl = qs("layer-opacity");
    sl.addEventListener("input", () => {
      const v = qs("layer-opacity-val");
      if (v) v.textContent = Math.round((Number(sl.value) * 100) / 255) + "%";
    });
    sl.addEventListener("change", async () => {
      if (!doc || editingBlocked || !doc.layers) return;
      const cur = doc.layers.find((l) => l.id === doc.layer);
      if (!cur) return;
      await sendCmd({ kind: "op", operation: { kind: "set-layer", layer: cur.id, layerValue: Object.assign({}, cur, { opacity: Number(sl.value) }) } });
      await refreshState();
    });
  }

  // --- Frames toolbar ---
  if (qs("btn-frame-prev")) qs("btn-frame-prev").onclick = () => playback.stepFrame(-1);
  if (qs("btn-frame-next")) qs("btn-frame-next").onclick = () => playback.stepFrame(1);
  if (qs("btn-frame-play")) qs("btn-frame-play").onclick = () => playback.toggle();
  if (qs("opt-onion")) qs("opt-onion").onclick = () => {
    onionSkin = !onionSkin;
    qs("opt-onion").classList.toggle("active", onionSkin);
    pushToolState();
    refreshState();
  };
  if (qs("btn-add-anim")) qs("btn-add-anim").onclick = async () => {
    if (!doc || editingBlocked) return;
    await sendCmd({ kind: "op", operation: { kind: "add-frame", durationMS: 100 } });
    await refreshState();
  };
  if (qs("btn-frame-add")) qs("btn-frame-add").onclick = async () => {
    if (!doc || editingBlocked) return;
    playback.stop();
    await sendCmd({ kind: "op", operation: { kind: "add-frame", durationMS: 100 } });
    await refreshState();
  };
  if (qs("btn-frame-dup")) qs("btn-frame-dup").onclick = async () => {
    if (!doc || editingBlocked) return;
    playback.stop();
    await sendCmd({ kind: "op", operation: { kind: "duplicate-frame", frame: doc.frame } });
    await refreshState();
  };
  if (qs("btn-frame-del")) qs("btn-frame-del").onclick = async () => {
    if (!doc || editingBlocked || !doc.frames || doc.frames.length <= 1) return;
    playback.stop();
    await sendCmd({ kind: "op", operation: { kind: "delete-frame", frame: doc.frame } });
    await refreshState();
  };

  bindShortcuts({
    isBlocked: () => editingBlocked,
    isDrawing: () => !!strokeId,
    hasDoc: () => !!doc,
    swapColors: () => { colorState.swap(true); applyHsvToPicker(colorState.activeColor); },
    togglePlayback: () => playback.toggle(),
    stepFrame: (d) => playback.stepFrame(d),
    cancelStroke: () => finishActiveStroke(true),
    clearLayer: () => sendCmd({ kind: "op", operation: { kind: "clear" } }),
  });

  (async () => {
    if (await pairIfNeeded()) {
      await refreshState();
      setInterval(() => { if (!strokeId && activePointer === null && inFlightCmds === 0) refreshState(); }, 1000);
    }
  })();
})();
