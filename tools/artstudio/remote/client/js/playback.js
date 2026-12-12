(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  function createPlaybackController(opts) {
    const { cv, ctx, schedulePreviewUpdate, framesEl, fetchFrame, getDoc, getSessionId, refreshState } = opts;
    const qs = (id) => document.getElementById(id);
    let playing = false, playTimer = 0, playIdx = 0, playNextDue = 0;
    let controller, snapshot;

    async function renderFrame(idx, signal) {
      const f = snapshot.frames[idx];
      const blob = await fetchFrame(snapshot, f.id, false, signal);
      const bitmap = await createImageBitmap(blob);
      try {
        if (signal.aborted || getDoc()?.documentGeneration !== snapshot.documentGeneration) return;
        ctx.clearRect(0, 0, cv.width, cv.height);
        ctx.drawImage(bitmap, 0, 0);
        schedulePreviewUpdate();
      } finally { bitmap.close(); }
      const doc = snapshot;
      const cntEl = qs("frame-counter");
      if (cntEl) cntEl.textContent = `${idx + 1} / ${doc.frames.length}`;
      if (framesEl) {
        framesEl.querySelectorAll(".frame-btn").forEach((b, i) => b.classList.toggle("active", i === idx));
      }
    }

    function stop(select = true) {
      controller?.abort();
      const wasPlaying = playing;
      playing = false;
      if (playTimer) { clearTimeout(playTimer); playTimer = 0; }
      const pb = qs("btn-frame-play");
      if (pb) {
        pb.classList.remove("active");
        const im = qs("img-frame-play");
        if (im) im.src = "icons/play.svg";
      }
      const doc = getDoc();
      if (select && wasPlaying && doc?.documentGeneration === snapshot?.documentGeneration && doc && doc.frames && doc.frames[playIdx] && doc.frames[playIdx].id !== doc.frame) {
        fetch("/api/art/select", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ sessionId: getSessionId(), documentKey: doc.documentKey, documentGeneration: doc.documentGeneration, frame: doc.frames[playIdx].id })
        }).then(() => refreshState());
      }
    }

    async function step() {
      const doc = getDoc();
      if (!playing || !doc || !doc.frames || doc.frames.length < 2) { stop(); return; }
      if (doc.documentGeneration !== snapshot.documentGeneration || doc.revision !== snapshot.revision) {
        stop(false); await refreshState(); return;
      }
      const frames = doc.frames;
      playIdx = (playIdx + 1) % frames.length;
      const signal = controller.signal;
      try { await renderFrame(playIdx, signal); }
      catch { if (!signal.aborted) { stop(false); await refreshState(); } return; }
      if (signal.aborted) return;
      const f = frames[playIdx];
      const delay = Math.max(16, Math.min(5000, f.durationMS || f.durationMs || f.duration || 100));
      const now = performance.now();
      playNextDue = Math.max(now, playNextDue + delay);
      playTimer = setTimeout(step, Math.max(0, playNextDue - now));
    }

    function toggle() {
      if (playing) { stop(); return; }
      const doc = getDoc();
      if (!doc || !doc.frames || doc.frames.length < 2) return;
      controller = new AbortController();
      snapshot = doc;
      playIdx = Math.max(0, doc.frames.findIndex((f) => f.id === doc.frame));
      playing = true;
      const pb = qs("btn-frame-play");
      if (pb) {
        pb.classList.add("active");
        const im = qs("img-frame-play");
        if (im) im.src = "icons/pause.svg";
      }
      const f = doc.frames[playIdx];
      const delay = Math.max(16, Math.min(5000, f.durationMS || f.durationMs || f.duration || 100));
      playNextDue = performance.now() + delay;
      playTimer = setTimeout(step, delay);
    }

    async function stepFrame(delta) {
      const doc = getDoc();
      if (!doc || !doc.frames || doc.frames.length < 2) return;
      stop();
      const frames = doc.frames;
      const curIdx = Math.max(0, frames.findIndex((f) => f.id === doc.frame));
      const nextIdx = (curIdx + delta + frames.length) % frames.length;
      await fetch("/api/art/select", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ sessionId: getSessionId(), documentKey: doc.documentKey, documentGeneration: doc.documentGeneration, frame: frames[nextIdx].id })
      });
      await refreshState();
    }

    return { stop, toggle, stepFrame, isPlaying: () => playing };
  }

  window.AegoRemote.createPlaybackController = createPlaybackController;
})();
