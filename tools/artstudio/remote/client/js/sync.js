(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  function createToolSync(getSessionId, getDoc, onRemoteState) {
    let lastRev = 0;
    let pushTimer = 0;
    let ignoreUntil = 0;

    function push(state) {
      const sid = getSessionId();
      const target = getDoc();
      if (!sid || !target) return;
      ignoreUntil = Date.now() + 500;
      clearTimeout(pushTimer);
      pushTimer = setTimeout(async () => {
        try {
          const r = await fetch("/api/art/tool", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              sessionId: sid,
              documentKey: target.documentKey,
              documentGeneration: target.documentGeneration,
              toolState: state,
            }),
          });
          const j = await r.json();
          if (j && j.toolState && j.toolState.revision) {
            lastRev = Math.max(lastRev, j.toolState.revision);
          }
        } catch (_) {}
      }, 60);
    }

    function applyIncoming(ts) {
      if (!ts || !ts.revision || ts.revision <= lastRev) return;
      if (Date.now() < ignoreUntil) return;
      lastRev = ts.revision;
      if (onRemoteState) onRemoteState(ts);
    }

    return { push, applyIncoming };
  }

  window.AegoRemote.createToolSync = createToolSync;
})();
