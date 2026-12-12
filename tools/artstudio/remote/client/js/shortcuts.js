(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  const TOOL_SHORTCUTS = {
    KeyB: "pencil",
    KeyE: "eraser",
    KeyG: "fill",
    KeyI: "eyedropper",
    KeyL: "line",
    KeyR: "rectangle",
    KeyO: "ellipse",
    KeyD: "gradient",
  };

  function bindShortcuts(handlers) {
    const qs = (id) => document.getElementById(id);
    function clickBtn(id) {
      const b = qs(id);
      if (b && !b.disabled) b.click();
    }

    window.addEventListener("keydown", (ev) => {
      const tag = ev.target && ev.target.tagName ? ev.target.tagName.toUpperCase() : "";
      const inInput = tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (ev.target && ev.target.isContentEditable);
      if (inInput) {
        if (ev.code === "Escape" && ev.target.blur) ev.target.blur();
        return;
      }

      const mod = ev.ctrlKey || ev.metaKey;
      if (mod && !ev.altKey) {
        if (ev.code === "KeyZ") {
          ev.preventDefault();
          if (!handlers.isBlocked()) clickBtn(ev.shiftKey ? "btn-redo" : "btn-undo");
          return;
        }
        if (ev.code === "KeyY") {
          ev.preventDefault();
          if (!handlers.isBlocked()) clickBtn("btn-redo");
          return;
        }
        if (ev.code === "KeyS") {
          ev.preventDefault();
          if (!handlers.isBlocked()) clickBtn("btn-save");
          return;
        }
        return;
      }
      if (ev.altKey) return;

      if (ev.code === "KeyX") { ev.preventDefault(); handlers.swapColors(); return; }
      if (ev.code === "Enter" && !handlers.isDrawing()) { ev.preventDefault(); handlers.togglePlayback(); return; }
      if (ev.code === "Comma" && !handlers.isDrawing()) { ev.preventDefault(); handlers.stepFrame(-1); return; }
      if (ev.code === "Period" && !handlers.isDrawing()) { ev.preventDefault(); handlers.stepFrame(1); return; }
      if (ev.code === "Escape") {
        if (handlers.isDrawing()) {
          ev.preventDefault();
          handlers.cancelStroke();
        }
        return;
      }

      if (TOOL_SHORTCUTS[ev.code]) {
        ev.preventDefault();
        const btn = document.querySelector(`.tool-btn[data-tool="${TOOL_SHORTCUTS[ev.code]}"]`);
        if (btn) btn.click();
        return;
      }

      if (ev.code === "BracketLeft") { ev.preventDefault(); clickBtn("sz-dec"); return; }
      if (ev.code === "BracketRight") { ev.preventDefault(); clickBtn("sz-inc"); return; }
      if (ev.code === "Equal" || ev.code === "NumpadAdd") { ev.preventDefault(); clickBtn("btn-zin"); return; }
      if (ev.code === "Minus" || ev.code === "NumpadSubtract") { ev.preventDefault(); clickBtn("btn-zout"); return; }
      if (ev.code === "Digit0" || ev.code === "Numpad0") { ev.preventDefault(); clickBtn("btn-fit"); return; }

      if ((ev.code === "Backspace" || ev.code === "Delete") && handlers.hasDoc() && !handlers.isBlocked() && !handlers.isDrawing()) {
        ev.preventDefault();
        handlers.clearLayer();
      }
    });
  }

  window.AegoRemote.bindShortcuts = bindShortcuts;
})();
