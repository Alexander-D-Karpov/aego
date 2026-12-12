(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  function createGestureEngine(cv, ctx) {
    let g = null;

    function stamp(p, delta) {
      const centers = [[p.x, p.y]];
      if (g.mirrorX) centers.push([g.w - 1 - p.x, p.y]);
      if (g.mirrorY) {
        const n = centers.length;
        for (let i = 0; i < n; i++) centers.push([centers[i][0], g.h - 1 - centers[i][1]]);
      }
      const half = Math.floor(g.size / 2);
      const unique = new Set();

      if (delta > 0 && !g.erase) {
        ctx.fillStyle = g.color;
      }

      for (const [cx, cy] of centers) {
        for (let by = 0; by < g.size; by++) {
          for (let bx = 0; bx < g.size; bx++) {
            if (g.round) {
              const dx = 2 * bx - g.size + 1, dy = 2 * by - g.size + 1;
              if (dx * dx + dy * dy > g.size * g.size) continue;
            }
            const vx = cx + bx - half;
            const vy = cy + by - half;
            if (vx < 0 || vy < 0 || vx >= g.w || vy >= g.h) continue;
            const key = vy * g.w + vx;
            if (unique.has(key)) continue;
            unique.add(key);

            if (delta < 0) {
              const h = (g.hits.get(key) || 0) - 1;
              g.hits.set(key, h);
              if (h === 0) {
                const orig = g.originals.get(key);
                if (orig) {
                  if (orig[3] === 0) ctx.clearRect(vx, vy, 1, 1);
                  else {
                    ctx.fillStyle = `rgba(${orig[0]},${orig[1]},${orig[2]},${orig[3] / 255})`;
                    ctx.fillRect(vx, vy, 1, 1);
                  }
                }
              }
              continue;
            }

            const h = (g.hits.get(key) || 0) + 1;
            g.hits.set(key, h);
            if (h > 1) continue;
            const off = key * 4;
            g.originals.set(key, [g.baseData[off], g.baseData[off + 1], g.baseData[off + 2], g.baseData[off + 3]]);
            if (g.erase) {
              ctx.clearRect(vx, vy, 1, 1);
            } else {
              ctx.fillStyle = g.color;
              ctx.fillRect(vx, vy, 1, 1);
            }
          }
        }
      }
    }

    function add(p) {
      const n = g.path.length;
      if (g.pixelPerfect && g.size === 1 && n >= 2) {
        const a = g.path[n - 2], b = g.path[n - 1];
        if (
          Math.abs(a.x - p.x) === 1 && Math.abs(a.y - p.y) === 1 &&
          Math.abs(a.x - b.x) + Math.abs(a.y - b.y) === 1 &&
          Math.abs(b.x - p.x) + Math.abs(b.y - p.y) === 1
        ) {
          stamp(b, -1);
          g.path.pop();
        }
      }
      g.path.push(p);
      stamp(p, 1);
    }

    function point(p) {
      if (!g) return;
      g.size = Math.max(1, Math.round(g.baseSize * (p.pressure || 1)));
      if (g.path.length === 0) { add(p); return; }
      const last = g.path[g.path.length - 1];
      if (last.x === p.x && last.y === p.y) return;
      let x0 = last.x, y0 = last.y, x1 = p.x, y1 = p.y;
      const dx = Math.abs(x1 - x0), dy = -Math.abs(y1 - y0);
      const sx = x0 < x1 ? 1 : -1, sy = y0 < y1 ? 1 : -1;
      let err = dx + dy, first = true;
      for (;;) {
        if (first) first = false;
        else add({ x: x0, y: y0 });
        if (x0 === x1 && y0 === y1) break;
        const e2 = 2 * err;
        if (e2 >= dy) { err += dy; x0 += sx; }
        if (e2 <= dx) { err += dx; y0 += sy; }
      }
    }

    function begin(opts, pt) {
      const baseImg = ctx.getImageData(0, 0, cv.width, cv.height);
      g = {
        path: [],
        hits: new Map(),
        originals: new Map(),
        baseData: baseImg.data,
        w: cv.width,
        h: cv.height,
        size: Math.max(1, opts.size),
        baseSize: Math.max(1, opts.size),
        erase: !!opts.erase,
        pixelPerfect: !!opts.pixelPerfect && opts.size === 1,
        round: !!opts.round,
        mirrorX: !!opts.mirrorX,
        mirrorY: !!opts.mirrorY,
        color: opts.color,
      };
      point(pt);
    }

    function clear() { g = null; }

    return { begin, point, clear };
  }

  window.AegoRemote.createGestureEngine = createGestureEngine;
})();
