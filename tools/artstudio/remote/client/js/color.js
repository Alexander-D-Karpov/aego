(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  function hexToRgba(hex) {
    const clean = String(hex || "#000000").replace("#", "");
    const norm = clean.length === 3 ? clean.split("").map((c) => c + c).join("") : clean.slice(0, 6);
    const n = parseInt(norm, 16) || 0;
    return { r: (n >> 16) & 255, g: (n >> 8) & 255, b: n & 255, a: 255 };
  }

  function rgbToHex(c) {
    const r = c.R ?? c.r ?? 0;
    const g = c.G ?? c.g ?? 0;
    const b = c.B ?? c.b ?? 0;
    const h = (v) => Math.max(0, Math.min(255, v | 0)).toString(16).padStart(2, "0");
    return "#" + h(r) + h(g) + h(b);
  }

  function hsvToHex(h, s, v) {
    const c = v * s;
    const x = c * (1 - Math.abs(((h / 60) % 2) - 1));
    const m = v - c;
    let r = 0, g = 0, b = 0;
    if (h < 60) [r, g, b] = [c, x, 0];
    else if (h < 120) [r, g, b] = [x, c, 0];
    else if (h < 180) [r, g, b] = [0, c, x];
    else if (h < 240) [r, g, b] = [0, x, c];
    else if (h < 300) [r, g, b] = [x, 0, c];
    else [r, g, b] = [c, 0, x];
    return rgbToHex({
      r: Math.round((r + m) * 255),
      g: Math.round((g + m) * 255),
      b: Math.round((b + m) * 255),
    });
  }

  function hexToHsv(hex) {
    const { r: rb, g: gb, b: bb } = hexToRgba(hex);
    const r = rb / 255, g = gb / 255, b = bb / 255;
    const mx = Math.max(r, g, b);
    const mn = Math.min(r, g, b);
    const d = mx - mn;
    let h = 0;
    if (d > 1e-6) {
      if (mx === r) h = 60 * (((g - b) / d) % 6);
      else if (mx === g) h = 60 * ((b - r) / d + 2);
      else h = 60 * ((r - g) / d + 4);
      if (h < 0) h += 360;
    }
    return { h, s: mx > 1e-6 ? d / mx : 0, v: mx };
  }

  function createColorState(onChange) {
    const st = {
      primary: "#ff696e",
      secondary: "#1a1d24",
      activeSlot: "primary",
    };
    const api = {
      get primary() { return st.primary; },
      get secondary() { return st.secondary; },
      get activeSlot() { return st.activeSlot; },
      get activeColor() { return st.activeSlot === "secondary" ? st.secondary : st.primary; },
      setSlot(slot) {
        st.activeSlot = slot === "secondary" ? "secondary" : "primary";
        api.syncUI();
        if (onChange) onChange(api, false);
      },
      setPrimary(hex, notify = true) {
        if (!hex) return;
        st.primary = hex.toLowerCase();
        api.syncUI();
        if (notify && onChange) onChange(api, true);
      },
      setSecondary(hex, notify = true) {
        if (!hex) return;
        st.secondary = hex.toLowerCase();
        api.syncUI();
        if (notify && onChange) onChange(api, true);
      },
      setActive(hex, notify = true) {
        if (st.activeSlot === "secondary") api.setSecondary(hex, notify);
        else api.setPrimary(hex, notify);
      },
      swap(notify = true) {
        const tmp = st.primary;
        st.primary = st.secondary;
        st.secondary = tmp;
        api.syncUI();
        if (notify && onChange) onChange(api, true);
      },
      syncUI() {
        const pEl = document.getElementById("swatch-primary");
        const sEl = document.getElementById("swatch-secondary");
        if (pEl) {
          pEl.style.background = st.primary;
          pEl.classList.toggle("active", st.activeSlot === "primary");
        }
        if (sEl) {
          sEl.style.background = st.secondary;
          sEl.classList.toggle("active", st.activeSlot === "secondary");
        }
      },
    };
    return api;
  }

  Object.assign(window.AegoRemote, {
    createColorState,
    hexToRgba,
    rgbToHex,
    hsvToHex,
    hexToHsv,
  });
})();
